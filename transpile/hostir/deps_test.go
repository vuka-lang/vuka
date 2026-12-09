package hostir

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// nodeTypes are the types of this package with an irNode method.
func nodeTypes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		af, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Name.Name != "irNode" || fd.Recv == nil {
				continue
			}
			if star, ok := fd.Recv.List[0].Type.(*ast.StarExpr); ok {
				if id, ok := star.X.(*ast.Ident); ok {
					out = append(out, id.Name)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// Every node type declares what it reads, so no node is added that the
// engine can skip wrongly or that the compiler forgets to annotate.
func TestEveryNodeDeclaresDeps(t *testing.T) {
	declared := map[string]bool{}
	depsMu.RLock()
	for typ := range depsFuncs {
		declared[typ.Elem().Name()] = true
	}
	depsMu.RUnlock()
	types := nodeTypes(t)
	if len(types) < 20 {
		t.Fatalf("found only %v: the scan is broken", types)
	}
	for _, name := range types {
		if !declared[name] {
			t.Errorf("hostir.%s has an irNode method and no RegisterDeps: declare what it reads in deps.go (or its own file's init)", name)
		}
	}
}

func TestDepsOfValue(t *testing.T) {
	d := Deps(&Value{P: Path{"rows", "title"}})
	if d.Opaque || !reflect.DeepEqual(d.Fields, []string{"rows"}) {
		t.Fatalf("%+v", d)
	}
	if !Deps(&Kit{}).Opaque {
		t.Fatal("a node not yet analysed is opaque")
	}
}

func TestDepsPanicsWithoutADeclaration(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Deps of an undeclared node type didn't panic")
		}
	}()
	Deps(undeclared{})
}

type undeclared struct{}

func (undeclared) irNode() {}

func TestDepsOfBranchesAndLoops(t *testing.T) {
	body := Tree{S: []string{"<i>", "", "</i>"}, D: []Node{
		&Value{P: Path{"r", "id"}, Esc: Text},
		&Send{Event: "Bump", On: "click", Args: []Operand{PathOf("r", "id"), PathOf("step")}},
	}}
	f := &For{Over: Path{"rows"}, As: "r", Tree: body}
	if d := Deps(f); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"rows", "step"}) {
		t.Fatalf("for: %+v", d)
	}
	if d := BodyDeps(f); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"step"}) {
		t.Fatalf("body: %+v", d)
	}
	i := &If{C: Cond{P: Path{"open"}}, Then: Tree{S: []string{"", ""}, D: []Node{&Value{P: Path{"title"}, Esc: Text}}}}
	if d := Deps(i); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"open", "title"}) {
		t.Fatalf("if: %+v", d)
	}
	sig := &If{C: Cond{X: &Expr{Sig: Path{"s"}}}, Then: Tree{S: []string{""}}}
	if !Deps(sig).Opaque {
		t.Fatal("a signal read is the browser's")
	}
	call := &ExprValue{X: Expr{Call: &FuncCall{Name: "app/money.Format"}}, Esc: Text}
	if !Deps(call).Opaque {
		t.Fatal("a function of the host's code is opaque")
	}
}

func TestMarshalWritesDeps(t *testing.T) {
	tr := Tree{S: []string{"", ""}, D: []Node{&If{C: Cond{P: Path{"open"}}, Then: Tree{S: []string{"x"}}}}}
	b, err := Marshal(&tr, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := `"deps":["open"]`; !strings.Contains(string(b), want) {
		t.Fatalf("%s lacks %s", b, want)
	}
	var back Tree
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
}

func TestDepsOfLetsAndLoopIndex(t *testing.T) {
	body := Tree{S: []string{"", "", ""}, D: []Node{
		&Let{Name: "n", X: Expr{Op: "len", Args: []Expr{{P: Path{"rows"}}}}},
		&Value{P: Path{"n"}, Esc: Text},
	}}
	i := &If{C: Cond{P: Path{"open"}}, Then: body}
	if d := Deps(i); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"open", "rows"}) {
		t.Fatalf("a let's name is not a field: %+v", d)
	}
	set := &If{C: Cond{P: Path{"open"}}, Then: Tree{S: []string{"", ""}, D: []Node{&Let{Name: "n", Set: true, X: Expr{P: Path{"a"}}}}}}
	if !Deps(set).Opaque {
		t.Fatal("a let assigning an outer name is opaque")
	}
	f := &For{Over: Path{"rows"}, As: "r", Index: "i", Tree: Tree{S: []string{"", ""}, D: []Node{&Value{P: Path{"i"}, Esc: Text}}}}
	if d := Deps(f); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"rows"}) {
		t.Fatalf("a loop's index is not a field: %+v", d)
	}
}

// Markup handed to a component reads what its tree reads, besides the names
// its content is given.
func TestDepsOfASlotValue(t *testing.T) {
	tree := Tree{S: []string{"<b>", "", "</b>"}, D: []Node{&Value{P: Path{"title"}, Esc: Text}}}
	e := &ExprValue{X: Expr{Slot: &SlotArg{Tree: tree}}, Esc: Text}
	if d := Deps(e); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"title"}) {
		t.Fatalf("slot: %+v", d)
	}
	let := Tree{S: []string{"", " ", ""}, D: []Node{&Value{P: Path{"row", "id"}, Esc: Text}, &Value{P: Path{"note"}, Esc: Text}}}
	e = &ExprValue{X: Expr{Slot: &SlotArg{Tree: let, Let: []string{"row"}}}, Esc: Text}
	if d := Deps(e); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"note"}) {
		t.Fatalf("slot with a let: %+v", d)
	}
	sig := Tree{S: []string{"", ""}, D: []Node{&ExprValue{X: Expr{Sig: Path{"s"}}, Esc: Text}}}
	if !Deps(&ExprValue{X: Expr{Slot: &SlotArg{Tree: sig}}, Esc: Text}).Opaque {
		t.Fatal("a signal read in a slot is the browser's")
	}
}

// The page's title and crumbs ($page) are the engine's, named by no field of
// the state: a node reading them renders every time (a layout's crumbs loop).
func TestDepsOfThePagesTitleAndCrumbs(t *testing.T) {
	f := &For{Over: Path{PageRoot, "crumbs"}, As: "c", Tree: Tree{S: []string{"", ""}, D: []Node{&Value{P: Path{"c", "Label"}, Esc: Text}}}}
	if !Deps(f).Opaque {
		t.Fatalf("a loop over the page's crumbs: %+v", Deps(f))
	}
	i := &If{C: Cond{P: Path{PageRoot, "title"}}, Then: Tree{S: []string{"x"}}}
	if !Deps(i).Opaque {
		t.Fatalf("a branch on the page's title: %+v", Deps(i))
	}
}
