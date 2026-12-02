package transpile_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// TestHostIR compiles each testdata/hostir/*.vuka.html for a host build and
// compares its IR with name.ir.json, or, for an err_ case, its errors with
// name.err. A case whose name has layout_ compiles as a layout
// (EmitLayoutIR).
func TestHostIR(t *testing.T) {
	cases, _ := filepath.Glob("testdata/hostir/*.vuka.html")
	if len(cases) == 0 {
		t.Fatal("no host IR cases")
	}
	for _, path := range cases {
		name := strings.TrimSuffix(filepath.Base(path), ".vuka.html")
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			emit := transpile.EmitIR
			if strings.Contains(name, "layout_") {
				emit = transpile.EmitLayoutIR
			}
			tree, err := emit(filepath.Base(path), src)
			if strings.HasPrefix(name, "err_") {
				var list transpile.ErrorList
				if !errors.As(err, &list) {
					t.Fatalf("an err_ case compiled, or failed with no ErrorList: %v", err)
				}
				var b strings.Builder
				for _, e := range list {
					b.WriteString(string(e.Code) + " " + e.Error() + "\n")
				}
				compare(t, strings.TrimSuffix(path, ".vuka.html")+".err", []byte(b.String()))
				return
			}
			if err != nil {
				t.Fatalf("only err_ cases may fail:\n%v", err)
			}
			checkAligned(t, "root", *tree)
			out, err := hostir.Marshal(tree, "  ")
			if err != nil {
				t.Fatal(err)
			}
			compare(t, strings.TrimSuffix(path, ".vuka.html")+".ir.json", out)
			var back hostir.Tree
			if err := json.Unmarshal(out, &back); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(&back, tree) {
				t.Errorf("the IR changed through JSON:\n%#v\nwant:\n%#v", back, *tree)
			}
		})
	}
}

// checkAligned fails unless every tree of t has one static more than
// dynamics.
func checkAligned(t *testing.T, at string, tr hostir.Tree) {
	t.Helper()
	if len(tr.S) != len(tr.D)+1 {
		t.Errorf("%s: %d statics, %d dynamics", at, len(tr.S), len(tr.D))
	}
	for _, d := range tr.D {
		switch d := d.(type) {
		case *hostir.If:
			checkAligned(t, at+".then", d.Then)
			if d.Else != nil {
				checkAligned(t, at+".else", *d.Else)
			}
		case *hostir.For:
			checkAligned(t, at+".for "+d.As, d.Tree)
		case *hostir.Rows:
			checkAligned(t, at+".rows "+d.As, d.Tree)
		case *hostir.Call:
			if d.Children != nil {
				checkAligned(t, at+".call "+d.Component, *d.Children)
			}
		}
	}
}

// TestHostIRRoundTrip: every node and operand form decodes to what was
// encoded, through encoding/json's escaping and hostir.Marshal's alike, so
// the structs are the schema.
func TestHostIRRoundTrip(t *testing.T) {
	leaf := func(s string) hostir.Tree { return hostir.Tree{S: []string{s}, D: []hostir.Node{}} }
	els := leaf("<i>none</i>")
	tree := &hostir.Tree{
		S: []string{`<main class="`, `"><h1>`, `</h1>`, ``, ``, `<button`, `>+</button><form`, `></form>`, ``, `<ul`, `>`, `</ul></main>`},
		D: []hostir.Node{
			&hostir.Cat{Parts: []hostir.Operand{hostir.Literal("page "), hostir.PathOf("theme")}},
			&hostir.Value{P: hostir.Path{"user", "name"}, Esc: hostir.Text},
			&hostir.If{C: hostir.Cond{P: hostir.Path{"ready"}}, Then: leaf("<b>ready</b>"), Else: &els},
			&hostir.For{Over: hostir.Path{"rooms"}, As: "room", Key: hostir.Path{"id"}, Tree: hostir.Tree{
				S: []string{"<li>", "</li>", ""},
				D: []hostir.Node{
					&hostir.Value{P: hostir.Path{"room", "title"}, Esc: hostir.Text},
					&hostir.For{Over: hostir.Path{"room", "cards"}, As: "room", Tree: leaf("<hr>")},
				},
			}},
			&hostir.If{C: hostir.Cond{Op: "ne", L: ptr(hostir.PathOf("count")), R: ptr(hostir.Literal(0))}, Then: leaf("x")},
			&hostir.Send{Event: "Add", On: "input", Args: []hostir.Operand{hostir.Literal(1), hostir.Literal("<&>"), hostir.Literal(true), hostir.Literal(nil), hostir.Literal(-2.5), hostir.PathOf("count")}},
			&hostir.Submit{Event: "Save", On: "submit"},
			&hostir.Slot{},
			&hostir.Upload{Field: "avatar", Class: "photo wide"},
			&hostir.Stream{P: hostir.Path{"messages"}},
			&hostir.Rows{Over: hostir.Path{"messages"}, As: "m", Key: hostir.Path{"id"}, Tree: hostir.Tree{
				S: []string{`<li data-vk-row="`, `"></li>`},
				D: []hostir.Node{&hostir.Value{P: hostir.Path{"m", "id"}, Esc: hostir.Attr}},
			}},
		},
	}
	for name, enc := range map[string]func(*hostir.Tree) ([]byte, error){
		"encoding/json": func(t *hostir.Tree) ([]byte, error) { return json.Marshal(t) },
		"hostir":        func(t *hostir.Tree) ([]byte, error) { return hostir.Marshal(t, "") },
		"indented":      func(t *hostir.Tree) ([]byte, error) { return hostir.Marshal(t, "\t") },
	} {
		b, err := enc(tree)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var back hostir.Tree
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, b)
		}
		if !reflect.DeepEqual(&back, tree) {
			t.Errorf("%s: decoded differs:\n%s", name, b)
		}
	}
	b, _ := hostir.Marshal(tree, "")
	for _, want := range []string{`{"t":"v","p":["user","name"],"esc":"text"}`, `"else":null`, `"key":null`, `{"lit":null}`, `{"op":"ne","l":{"p":["count"]},"r":{"lit":0}}`, `"c":["ready"]`, `{"t":"submit","event":"Save","on":"submit"}`, `{"lit":"<&>"}`, `{"t":"slot"}`, `{"t":"upload","field":"avatar","class":"photo wide"}`, `{"t":"stream","p":["messages"]}`, `{"t":"rows","over":["messages"],"as":"m","key":["id"],"tree":`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the document lacks %s:\n%s", want, b)
		}
	}
	for _, bad := range []string{`{"s":["a","b"],"d":[]}`, `{"s":[""],"d":[{"t":"loop"}]}`, `{"s":["",""],"d":[{"t":"if","c":{"op":"lt"},"then":{"s":[""],"d":[]},"else":null}]}`} {
		var tr hostir.Tree
		if err := json.Unmarshal([]byte(bad), &tr); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}

func ptr[T any](v T) *T { return &v }
