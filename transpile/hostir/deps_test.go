package hostir

import (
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
	if !Deps(&Call{}).Opaque {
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
