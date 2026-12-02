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
// (EmitLayoutIR); one with a name.signals file is a page whose signals are
// the names the file lists.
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
			if sig, err := os.ReadFile(strings.TrimSuffix(path, ".vuka.html") + ".signals"); err == nil {
				emit = func(name string, src []byte) (*hostir.Tree, error) {
					b, err := transpile.EmitHost([]transpile.HostTemplate{{Name: name, Src: src, Signals: strings.Fields(string(sig))}}, nil)
					if err != nil {
						return nil, err
					}
					return b.Pages[name], nil
				}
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
		case *hostir.Await:
			checkAligned(t, at+".await", d.Then)
			for _, arm := range []*hostir.Tree{d.Fallback, d.Error} {
				if arm != nil {
					checkAligned(t, at+".await arm", *arm)
				}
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
		S: []string{`<main class="`, `"><h1>`, `</h1>`, ``, ``, `<button`, `>+</button><form`, `></form>`, ``, `<ul`, `>`, `</ul>`, `</main>`},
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
			&hostir.Await{Groups: []string{"orders"}, Then: leaf("<p>done</p>"), Fallback: &els, Error: &hostir.Tree{S: []string{"<b>", "</b>"}, D: []hostir.Node{&hostir.Value{P: hostir.Path{"err"}, Esc: hostir.Text}}}, Let: "err", Wait: ptr(int64(200)), Delay: ptr(int64(0))},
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
	for _, want := range []string{`{"t":"v","p":["user","name"],"esc":"text"}`, `"else":null`, `"key":null`, `{"lit":null}`, `{"op":"ne","l":{"p":["count"]},"r":{"lit":0}}`, `"c":["ready"]`, `{"t":"submit","event":"Save","on":"submit"}`, `{"lit":"<&>"}`, `{"t":"slot"}`, `{"t":"upload","field":"avatar","class":"photo wide"}`, `{"t":"stream","p":["messages"]}`, `{"t":"rows","over":["messages"],"as":"m","key":["id"],"tree":`, `{"t":"await","groups":["orders"],"then":{"s":["<p>done</p>"],"d":[]},"fallback":{"s":["<i>none</i>"],"d":[]},"error":{"s":["<b>","</b>"],"d":[{"t":"v","p":["err"],"esc":"text"}]},"let":"err","wait":200,"delay":0}`} {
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

// TestHostIRChainsRoundTrip: a js node's ops keep their arguments' order
// and values through JSON, and the binding nodes' expressions every form.
func TestHostIRChainsRoundTrip(t *testing.T) {
	tree := &hostir.Tree{
		S: []string{`<button`, `>`, `</button><p`, `>`, `</p>`},
		D: []hostir.Node{
			&hostir.JS{On: "click", Ops: []hostir.Op{
				hostir.NewOp("toggle_class", "to", map[string]string{"ref": "menu"}, "names", []string{"open"}),
				hostir.NewOp("state_set", "sig", hostir.Path{"tab"}, "v", hostir.Literal("<env>")),
				hostir.NewOp("push", "event", "Save", "args", []any{hostir.PathOf("it", "id"), map[string]any{"$read": map[string]bool{"value": true}}}, "on_ok", []hostir.Op{hostir.NewOp("hide")}),
			}},
			&hostir.Bind{X: hostir.Expr{Op: "+", Args: []hostir.Expr{{Sig: hostir.Path{"n"}}, {Lit: json.RawMessage("1")}}}},
			&hostir.BindAttr{Name: "hidden", X: hostir.Expr{Op: "!", Args: []hostir.Expr{{Sig: hostir.Path{"open"}}}}},
			&hostir.Bind{X: hostir.Expr{Op: "&&", Args: []hostir.Expr{{P: hostir.Path{"ready"}}, {Lit: json.RawMessage("null")}}}},
		},
	}
	b, err := hostir.Marshal(tree, "")
	if err != nil {
		t.Fatal(err)
	}
	var back hostir.Tree
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	if !reflect.DeepEqual(&back, tree) {
		t.Errorf("decoded differs:\n%s\n%#v", b, back)
	}
	for _, want := range []string{
		`["toggle_class",{"to":{"ref":"menu"},"names":["open"]}]`,
		`["state_set",{"sig":["tab"],"v":{"lit":"<env>"}}]`,
		`"on_ok":[["hide",{}]]`,
		`{"t":"bind","x":{"op":"+","args":[{"sig":["n"]},{"lit":1}]}}`,
		`{"t":"battr","name":"hidden","x":{"op":"!","args":[{"sig":["open"]}]}}`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the document lacks %s:\n%s", want, b)
		}
	}
	for _, bad := range []string{
		`{"s":["",""],"d":[{"t":"bind","x":{"op":"*","args":[]}}]}`,
		`{"s":["",""],"d":[{"t":"bind","x":{"op":"!","args":[]}}]}`,
		`{"s":["",""],"d":[{"t":"js","on":"click","ops":[["x"]]}]}`,
		`{"s":["",""],"d":[{"t":"js","on":"click","ops":[["x",[]]]}]}`,
		`{"s":["",""],"d":[{"t":"bind","x":{"q":1}}]}`,
	} {
		var tr hostir.Tree
		if err := json.Unmarshal([]byte(bad), &tr); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}
