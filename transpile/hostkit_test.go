package transpile_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// withKit compiles with the kit schema testdata/hostkit/kitschema.json, a
// copy of what the ui module generates (live/host/kitschema.json).
func withKit(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile("testdata/hostkit/kitschema.json")
	if err != nil {
		t.Fatal(err)
	}
	k, err := hostir.DecodeKitSchema(b)
	if err != nil {
		t.Fatal(err)
	}
	transpile.HostKit = k
	t.Cleanup(func() { transpile.HostKit = nil })
}

// TestHostKit compiles each testdata/hostkit/<case>/ as a host build with
// the ui kit — its <ui.…> tags kit nodes, unless the build declares a
// template component of the name — and compares its IR with
// build.ir.json, or, for an err_ case, its errors with errors.err.
func TestHostKit(t *testing.T) {
	withKit(t)
	cases, _ := filepath.Glob("testdata/hostkit/*")
	for _, dir := range cases {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		name := filepath.Base(dir)
		t.Run(name, func(t *testing.T) {
			var pages, comps []transpile.HostTemplate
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
				if strings.Contains("/"+tpl.Name, "/components/") {
					comps = append(comps, tpl)
				} else {
					pages = append(pages, tpl)
				}
				return nil
			})
			b, err := transpile.EmitHost(pages, comps)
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
			out := marshalBuild(t, b)
			compare(t, filepath.Join(dir, "build.ir.json"), out)
			var back struct {
				Components []*hostir.Component     `json:"components"`
				Pages      map[string]*hostir.Tree `json:"pages"`
			}
			if err := json.Unmarshal(out, &back); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(back.Components, b.Components) || !reflect.DeepEqual(back.Pages, b.Pages) {
				t.Errorf("the IR changed through JSON")
			}
		})
	}
}

// Without a kit schema, a <ui.…> tag is a template component's tag as any
// other: what a compiler that links no ui module reports.
func TestHostKitNone(t *testing.T) {
	_, err := transpile.EmitIR("p.vuka.html", []byte(`<main><ui.Button>x</ui.Button></main>`))
	var list transpile.ErrorList
	if !errors.As(err, &list) || len(list) != 1 || list[0].Code != "E0365" {
		t.Fatalf("got %v", err)
	}
}
