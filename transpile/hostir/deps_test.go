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

// A loop over a whole number reads its count, as one over a list reads the
// list; its body's reads are the same either way.
func TestDepsOfACountLoop(t *testing.T) {
	body := Tree{S: []string{"<i>", "", "", "</i>"}, D: []Node{&Value{P: Path{"i"}, Esc: Text}, &Value{P: Path{"step"}, Esc: Text}}}
	count := &For{Count: &Operand{X: &Expr{Op: "len", Args: []Expr{{P: Path{"items"}}}}}, As: "i", Tree: body}
	over := &For{Over: Path{"items"}, As: "i", Tree: body}
	if d, o := Deps(count), Deps(over); d.Opaque || !reflect.DeepEqual(d, o) || !reflect.DeepEqual(d.Fields, []string{"items", "step"}) {
		t.Fatalf("count %+v, over %+v", d, o)
	}
	if d := BodyDeps(count); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"step"}) {
		t.Fatalf("body: %+v", d)
	}
	sum := &For{Count: &Operand{X: &Expr{Op: "+", Args: []Expr{{P: Path{"n"}}, {Lit: json.RawMessage("1")}}}}, As: "_", Tree: Tree{S: []string{"x"}}}
	if d := Deps(sum); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"n"}) {
		t.Fatalf("n + 1: %+v", d)
	}
	lit := &For{Count: &Operand{Lit: json.RawMessage("3")}, As: "_", Tree: Tree{S: []string{"x"}}}
	if d := Deps(lit); d.Opaque || len(d.Fields) != 0 {
		t.Fatalf("a literal count reads nothing: %+v", d)
	}
	// the count is read outside the body: an outer loop's item is no field,
	// the loop's own name is
	outer := &For{Over: Path{"rows"}, As: "r", Tree: Tree{S: []string{"", ""}, D: []Node{
		&For{Count: &Operand{P: Path{"r", "n"}}, As: "r", Tree: Tree{S: []string{"", ""}, D: []Node{&Value{P: Path{"r"}, Esc: Text}}}},
	}}}
	if d := Deps(outer); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"rows"}) {
		t.Fatalf("nested: %+v", d)
	}
	sig := &For{Count: &Operand{X: &Expr{Sig: Path{"n"}}}, As: "_", Tree: Tree{S: []string{"x"}}}
	if !Deps(sig).Opaque {
		t.Fatal("a count a signal holds is the browser's")
	}
}

// An action prop, a slot and a spread read the param holding them; a slot's
// arguments and fallback are read in the component's scope.
func TestDepsOfActsSlotsAndSpreads(t *testing.T) {
	if d := Deps(&Act{P: Path{"OnClick"}, On: "click"}); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"OnClick"}) {
		t.Fatalf("act: %+v", d)
	}
	fb := &Tree{S: []string{"<em>", "", "</em>"}, D: []Node{&Value{P: Path{"Empty"}, Esc: Text}}}
	cs := &CSlot{P: Path{"Row"}, Args: []Operand{PathOf("r"), PathOf("Step")}, Fallback: fb}
	f := &For{Over: Path{"Rows"}, As: "r", Tree: Tree{S: []string{"<li>", "</li>"}, D: []Node{cs}}}
	if d := Deps(f); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"Empty", "Row", "Rows", "Step"}) {
		t.Fatalf("cslot in a loop: %+v", d)
	}
	if d := Deps(&Spread{P: Path{"Fallthrough"}, Tag: "input", Mode: "all"}); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"Fallthrough"}) {
		t.Fatalf("spread: %+v", d)
	}
	if d := Deps(&Icon{Name: "x"}); d.Opaque || d.Fields == nil || len(d.Fields) != 0 {
		t.Fatalf("an icon reads nothing: %+v", d)
	}
	if !Deps(&Children{}).Opaque || !Deps(&FwdEl{Tag: "div"}).Opaque {
		t.Fatal("the caller's content and passed-on attributes are no field's")
	}
	// an act's binding, as the caller writes it: a slot argument with Act
	send := Tree{S: []string{"", ""}, D: []Node{&Send{Event: "Pick", On: "click", Args: []Operand{PathOf("sel")}}}}
	call := &Call{Component: "Button", Args: map[string]Operand{"OnClick": {X: &Expr{Slot: &SlotArg{Tree: send, Act: true}}}}}
	if d := Deps(call); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"sel"}) {
		t.Fatalf("call with an action prop: %+v", d)
	}
}

// A call reads what its tag passes on and what its asChild element writes.
func TestDepsOfACallsPassedOnAttributes(t *testing.T) {
	call := &Call{Component: "Card",
		Fwd: []FwdAttr{
			{Name: "title", X: &Operand{P: Path{"title"}}},
			{Name: "class", Parts: []Operand{Literal("card "), PathOf("tone")}},
			{Name: "onclick", Tree: &Tree{S: []string{"", ""}, D: []Node{&Send{Event: "Open", On: "click", Args: []Operand{PathOf("id")}}}}},
		},
		AsChild: &FwdChild{Tag: "a", Attrs: []FwdAttr{{Name: "href", X: &Operand{P: Path{"href"}}}},
			Kids: &Tree{S: []string{"", ""}, D: []Node{&Value{P: Path{"label"}, Esc: Text}}}},
	}
	if d := Deps(call); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"href", "id", "label", "title", "tone"}) {
		t.Fatalf("%+v", d)
	}
}

// A server read of a synced signal is the browser's, and an autoid is counted
// out by the render: neither is a field the engine versions.
func TestDepsOfSignalValuesAndAutoIDs(t *testing.T) {
	if !Deps(&ExprValue{X: Expr{SigVal: Path{"open"}}, Esc: Text}).Opaque {
		t.Fatal("sigval")
	}
	id := &Call{Component: "Field", Args: map[string]Operand{"ID": {X: &Expr{Op: "autoid", Args: []Expr{{Lit: json.RawMessage(`"f@1"`)}}}}}}
	if !Deps(id).Opaque {
		t.Fatal("autoid")
	}
	ft := &ExprValue{X: Expr{Op: "ftclass", Args: []Expr{{P: Path{"Fallthrough"}}}}, Esc: Attr}
	if d := Deps(ft); d.Opaque || !reflect.DeepEqual(d.Fields, []string{"Fallthrough"}) {
		t.Fatalf("ftclass: %+v", d)
	}
}

// The nodes read since W2 reach $page the same way: a count, a slot's
// argument, an action's binding and a passed-on attribute reading the page's
// title or crumbs make their node opaque, never a "$page" dep.
func TestDepsOfThePageThroughCountsSlotsAndFwd(t *testing.T) {
	crumbs := Expr{Op: "len", Args: []Expr{{P: Path{PageRoot, "crumbs"}}}}
	for name, n := range map[string]Node{
		"count": &For{Count: &Operand{X: &crumbs}, As: "i", Tree: Tree{S: []string{"x"}}},
		"cslot": &If{C: Cond{P: Path{"open"}}, Then: Tree{S: []string{"", ""}, D: []Node{&CSlot{P: Path{"Row"}, Args: []Operand{PathOf(PageRoot, "title")}}}}},
		"act":   &Call{Component: "Button", Args: map[string]Operand{"OnClick": {X: &Expr{Slot: &SlotArg{Act: true, Tree: Tree{S: []string{"", ""}, D: []Node{&Send{Event: "Go", On: "click", Args: []Operand{PathOf(PageRoot, "title")}}}}}}}}},
		"fwd":   &Call{Component: "Card", Fwd: []FwdAttr{{Name: "title", X: &Operand{P: Path{PageRoot, "title"}}}}},
	} {
		if d := Deps(n); !d.Opaque {
			t.Errorf("%s: %+v", name, d)
		}
		b, err := Marshal(&Tree{S: []string{"", ""}, D: []Node{n}}, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"deps"`) {
			t.Errorf("%s writes a $page dep: %s", name, b)
		}
	}
}
