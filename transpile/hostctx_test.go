package transpile_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// TestHostContext compiles each testdata/hostctx/<case>/ as a host build
// told its template variables by context.json ({"vars": the manifest's
// context, "state": a page's fields by file name}): the templates under
// components/ its components, layouts/ its layouts, the others its pages.
// It compares the build with build.ir.json, each layout's tree after it
// under a // name line, or, for an err_ case, its errors with errors.err;
// a HostContext the compiler refuses is its error in errors.err.
func TestHostContext(t *testing.T) {
	cases, _ := filepath.Glob("testdata/hostctx/*")
	if len(cases) == 0 {
		t.Fatal("no host context cases")
	}
	for _, dir := range cases {
		name := filepath.Base(dir)
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(dir, "context.json"))
			if err != nil {
				t.Fatal(err)
			}
			var ctx transpile.HostContext
			if err := json.Unmarshal(raw, &struct {
				Vars  *[]hostir.ContextVar `json:"vars"`
				State *map[string][]string `json:"state"`
			}{&ctx.Vars, &ctx.State}); err != nil {
				t.Fatal(err)
			}
			var pages, comps, layouts []transpile.HostTemplate
			filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(path, ".vuka.html") {
					return err
				}
				src, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				rel, _ := filepath.Rel(dir, path)
				tpl := transpile.HostTemplate{Name: filepath.ToSlash(rel), Src: src}
				switch {
				case strings.HasPrefix(tpl.Name, "components/"):
					comps = append(comps, tpl)
				case strings.HasPrefix(tpl.Name, "layouts/"):
					layouts = append(layouts, tpl)
				default:
					pages = append(pages, tpl)
				}
				return nil
			})
			var list transpile.ErrorList
			b, err := transpile.EmitHostContext(pages, comps, &ctx)
			if !errors.As(err, &list) && err != nil {
				compare(t, filepath.Join(dir, "errors.err"), []byte(err.Error()+"\n"))
				return
			}
			lays := map[string]*hostir.Tree{}
			for _, l := range layouts {
				tree, lerr := transpile.EmitLayoutIRContext(l.Name, l.Src, &ctx)
				var ll transpile.ErrorList
				if errors.As(lerr, &ll) {
					list = append(list, ll...)
				}
				lays[l.Name] = tree
			}
			if strings.HasPrefix(name, "err_") {
				if len(list) == 0 {
					t.Fatalf("an err_ case compiled")
				}
				var out strings.Builder
				for _, e := range list {
					out.WriteString(string(e.Code) + " " + e.Error() + "\n")
				}
				compare(t, filepath.Join(dir, "errors.err"), []byte(out.String()))
				return
			}
			if len(list) > 0 {
				t.Fatalf("only err_ cases may fail:\n%v", list)
			}
			out := marshalBuild(t, b)
			for _, l := range layouts {
				tr, err := hostir.Marshal(lays[l.Name], "  ")
				if err != nil {
					t.Fatal(err)
				}
				out = append(append(out, "\n// "+l.Name+"\n"...), tr...)
			}
			compare(t, filepath.Join(dir, "build.ir.json"), out)
		})
	}
}

// TestHostContextPlain: without a HostContext a build reads no variables:
// request.path is a state path, and a component reading site has it as
// a param, as before template variables.
func TestHostContextPlain(t *testing.T) {
	page := transpile.HostTemplate{Name: "pages/index.vuka.html", Src: []byte(`<p>{request.nope}</p><components.Card/>`)}
	card := transpile.HostTemplate{Name: "pages/components/card.vuka.html", Src: []byte(`<b>{site.title}</b>`)}
	plain, err := transpile.EmitHost([]transpile.HostTemplate{page}, []transpile.HostTemplate{card})
	if err != nil {
		t.Fatal(err)
	}
	if ps := plain.Components[0].Params; len(ps) != 1 || ps[0].Name != "site" {
		t.Fatalf("plain build: site isn't the card's param: %+v", ps)
	}
	b, err := transpile.EmitHostContext([]transpile.HostTemplate{{Name: page.Name, Src: []byte(`<p>{request.path}</p><components.Card/>`)}}, []transpile.HostTemplate{card},
		&transpile.HostContext{Vars: []hostir.ContextVar{{Name: "site"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Components[0].Params) != 0 {
		t.Errorf("a template variable became a param: %+v", b.Components[0].Params)
	}
}

// TestHostContextMessages: messages, the engine's flash messages, is a
// built-in every template reads with no declaration, members unchecked.
func TestHostContextMessages(t *testing.T) {
	src := []byte("for _, m := range messages { <p class={m.level}>{m.text}</p> }\n")
	hc := &transpile.HostContext{State: map[string][]string{"index.vuka.html": {}}}
	if _, err := transpile.EmitHostContext([]transpile.HostTemplate{{Name: "index.vuka.html", Src: src}}, nil, hc); err != nil {
		t.Fatalf("a page reading messages: %v", err)
	}
	err := hostir.CheckContext([]hostir.ContextVar{{Name: "messages"}})
	if err == nil {
		t.Error("a host variable named messages: no error")
	}
}

// TestHostCtxPlain: ctx, the signed-in visitor, is every host build's —
// told no variables too: a component reading ctx.user takes no param, a
// ctx.can compiles to the operation can, and a loop's item can't be
// named ctx (E0394).
func TestHostCtxPlain(t *testing.T) {
	page := transpile.HostTemplate{Name: "pages/index.vuka.html", Src: []byte("<main>\n  if ctx.can(\"orders.read\") {\n    <b>orders</b>\n  }\n  <components.Card/>\n</main>\n")}
	card := transpile.HostTemplate{Name: "pages/components/card.vuka.html", Src: []byte("if ctx.user {\n  <b>{ctx.user.name}</b>\n}\n")}
	b, err := transpile.EmitHost([]transpile.HostTemplate{page}, []transpile.HostTemplate{card})
	if err != nil {
		t.Fatal(err)
	}
	if ps := b.Components[0].Params; len(ps) != 0 {
		t.Fatalf("ctx became the card's param: %+v", ps)
	}
	out, err := hostir.Marshal(b.Pages[page.Name], "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `{"op":"can","args":[{"lit":"orders.read"}]}`) {
		t.Fatalf("ctx.can: %s", out)
	}
	_, err = transpile.EmitHost([]transpile.HostTemplate{{Name: "pages/x.vuka.html", Src: []byte("<ul>\n  for _, ctx := range items {\n    <li>{ctx}</li>\n  }\n</ul>\n")}}, nil)
	if err == nil || !strings.Contains(err.Error(), "a loop's item named ctx") {
		t.Fatalf("a loop's item named ctx: %v", err)
	}
	var x hostir.Expr
	if err := json.Unmarshal([]byte(`{"op":"can","args":[{"lit":"a"}]}`), &x); err != nil || x.Op != hostir.CanOp {
		t.Fatalf("decoding can: %v %+v", err, x)
	}
}
