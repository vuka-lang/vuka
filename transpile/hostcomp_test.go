package transpile_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// TestHostComponents compiles each testdata/hostcomp/<case>/ as a host
// build — the templates under a components directory its components, the
// others its pages — and compares its IR with build.ir.json, or, for an
// err_ case, its errors with errors.err.
func TestHostComponents(t *testing.T) {
	cases, _ := filepath.Glob("testdata/hostcomp/*")
	if len(cases) == 0 {
		t.Fatal("no host component cases")
	}
	for _, dir := range cases {
		name := filepath.Base(dir)
		t.Run(name, func(t *testing.T) {
			var pages, comps, layouts []transpile.HostTemplate
			// params.json declares the typed components' params by file
			declared := map[string][]transpile.HostParam{}
			// live.json lists the live components' files
			liveFiles := map[string]bool{}
			if b, err := os.ReadFile(filepath.Join(dir, "live.json")); err == nil {
				var files []string
				if err := json.Unmarshal(b, &files); err != nil {
					t.Fatal(err)
				}
				for _, f := range files {
					liveFiles[f] = true
				}
			}
			if b, err := os.ReadFile(filepath.Join(dir, "params.json")); err == nil {
				var m map[string][][]string
				if err := json.Unmarshal(b, &m); err != nil {
					t.Fatal(err)
				}
				for f, ps := range m {
					declared[f] = []transpile.HostParam{}
					for _, p := range ps {
						hp := transpile.HostParam{Name: p[0], Type: p[1]}
						if len(p) > 2 {
							hp.Slot = slotSpec(t, p[2])
						}
						hp.Required = len(p) > 3
						declared[f] = append(declared[f], hp)
					}
				}
			}
			filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(path, ".vuka.html") {
					return err
				}
				src, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				rel, _ := filepath.Rel(dir, path)
				tpl := transpile.HostTemplate{Name: filepath.ToSlash(rel), Src: src, Params: declared[filepath.ToSlash(rel)], Live: liveFiles[filepath.ToSlash(rel)]}
				// a name.signals file lists the signals of its page, or of its live component
				if sig, err := os.ReadFile(strings.TrimSuffix(path, ".vuka.html") + ".signals"); err == nil {
					tpl.Signals = strings.Fields(string(sig))
				}
				switch {
				case strings.Contains("/"+tpl.Name, "/components/"):
					comps = append(comps, tpl)
				case strings.Contains("/"+tpl.Name, "/layouts/"):
					layouts = append(layouts, tpl)
				default:
					pages = append(pages, tpl)
				}
				return nil
			})
			b, err := transpile.EmitHostLayouts(pages, layouts, comps, nil, nil)
			if strings.HasPrefix(name, "err_") {
				var list transpile.ErrorList
				if !errors.As(err, &list) {
					t.Fatalf("an err_ case compiled, or failed with no ErrorList: %v", err)
				}
				var out strings.Builder
				for _, e := range list {
					out.WriteString(string(e.Code) + " " + e.Error() + "\n")
				}
				compare(t, filepath.Join(dir, "errors.err"), []byte(out.String()))
				return
			}
			if err != nil {
				t.Fatalf("only err_ cases may fail:\n%v", err)
			}
			for _, c := range b.Components {
				checkAligned(t, c.Name, c.IR)
			}
			for n, p := range b.Pages {
				checkAligned(t, n, *p)
			}
			for n, l := range b.Layouts {
				checkAligned(t, n, *l)
			}
			out := marshalBuild(t, b)
			compare(t, filepath.Join(dir, "build.ir.json"), out)
			var back struct {
				Components []*hostir.Component     `json:"components"`
				Pages      map[string]*hostir.Tree `json:"pages"`
			}
			if err := json.Unmarshal(out, &back); err != nil {
				t.Fatal(err)
			}
			if len(b.Components) > 0 && !reflect.DeepEqual(back.Components, b.Components) || !reflect.DeepEqual(back.Pages, b.Pages) {
				t.Errorf("the IR changed through JSON")
			}
		})
	}
}

// marshalBuild is a build as one document: its components, then its pages
// by name.
func marshalBuild(t *testing.T, b *transpile.HostBuild) []byte {
	t.Helper()
	cs, err := hostir.MarshalComponents(b.Components, "  ")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.WriteString("{\n\"components\": ")
	out.Write(bytes.TrimSpace(cs))
	out.WriteString(",\n\"pages\": {")
	names := make([]string, 0, len(b.Pages))
	for n := range b.Pages {
		names = append(names, n)
	}
	sort.Strings(names)
	for i, n := range names {
		p, err := hostir.Marshal(b.Pages[n], "  ")
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			out.WriteString(",")
		}
		q, _ := json.Marshal(n)
		out.WriteString("\n" + string(q) + ": ")
		out.Write(bytes.TrimSpace(p))
	}
	out.WriteString("\n}")
	if len(b.Layouts) > 0 {
		out.WriteString(",\n\"layouts\": {")
		names = names[:0]
		for n := range b.Layouts {
			names = append(names, n)
		}
		sort.Strings(names)
		for i, n := range names {
			p, err := hostir.Marshal(b.Layouts[n], "  ")
			if err != nil {
				t.Fatal(err)
			}
			if i > 0 {
				out.WriteString(",")
			}
			q, _ := json.Marshal(n)
			out.WriteString("\n" + string(q) + ": ")
			out.Write(bytes.TrimSpace(p))
		}
		out.WriteString("\n}")
	}
	out.WriteString("\n}\n")
	return out.Bytes()
}

// TestHostComponentRoundTrip: a call and a children node, and a component
// declaration, decode to what was encoded.
func TestHostComponentRoundTrip(t *testing.T) {
	kids := hostir.Tree{S: []string{"<i>", "</i>"}, D: []hostir.Node{&hostir.Value{P: hostir.Path{"user", "name"}, Esc: hostir.Text}}}
	c := &hostir.Component{
		Name:     "components.Card",
		Params:   []hostir.Param{{Name: "title", Kind: hostir.KindAny}, {Name: "tags", Kind: hostir.KindList}},
		Children: true,
		IR: hostir.Tree{S: []string{"<div>", "", "", "</div>"}, D: []hostir.Node{
			&hostir.Value{P: hostir.Path{"title"}, Esc: hostir.Text},
			&hostir.Children{},
			&hostir.Call{Component: "components.Badge", Args: map[string]hostir.Operand{"n": hostir.Literal(2), "on": hostir.PathOf("title")}, Children: &kids},
		}},
	}
	b, err := hostir.MarshalComponent(c, "")
	if err != nil {
		t.Fatal(err)
	}
	var back hostir.Component
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&back, c) {
		t.Errorf("decoded differs:\n%s", b)
	}
	for _, want := range []string{`{"t":"children"}`, `{"t":"call","component":"components.Badge","args":{"n":{"lit":2},"on":{"p":["title"]}},"children":{`, `"params":[{"name":"title","kind":"any"}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the document lacks %s:\n%s", want, b)
		}
	}
	var tr hostir.Tree
	if err := json.Unmarshal([]byte(`{"s":["",""],"d":[{"t":"call","args":{}}]}`), &tr); err == nil {
		t.Error("a call without its component decoded")
	}
}

// slotSpec reads a params.json slot: "n" a Node, "f2" a func of two
// values, "r:Cell|Header=n,Cell=f2,Align" a repeated slot whose element
// has those fields and fills its Cell with the tag's content.
func slotSpec(t *testing.T, s string) *transpile.HostSlot {
	t.Helper()
	switch {
	case s == "n":
		return &transpile.HostSlot{Kind: 'n'}
	case strings.HasPrefix(s, "f"):
		n, err := strconv.Atoi(s[1:])
		if err != nil {
			t.Fatalf("slot %q", s)
		}
		return &transpile.HostSlot{Kind: 'f', Args: n}
	case strings.HasPrefix(s, "r:"):
		content, fields, _ := strings.Cut(s[2:], "|")
		sl := &transpile.HostSlot{Kind: 'r', Args: -1, Content: content}
		for _, f := range strings.Split(fields, ",") {
			name, kind, has := strings.Cut(f, "=")
			p := transpile.HostParam{Name: name, Type: "string"}
			if has {
				p.Type, p.Slot = "slot", slotSpec(t, kind)
			}
			sl.Elem = append(sl.Elem, p)
		}
		return sl
	}
	t.Fatalf("slot %q", s)
	return nil
}
