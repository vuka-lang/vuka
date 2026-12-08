package transpile_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/tsprops"
	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// TestHostIslands compiles each testdata/hostisland/<case>/ as a host
// build placing the islands of its islands directory — each file there an
// island named by its name, its props read from its own types — and
// compares its IR with build.ir.json, or, for an err_ case, its errors
// with errors.err. A case without an islands directory is a build
// without one.
func TestHostIslands(t *testing.T) {
	cases, _ := filepath.Glob("testdata/hostisland/*")
	if len(cases) == 0 {
		t.Fatal("no host island cases")
	}
	for _, dir := range cases {
		name := filepath.Base(dir)
		t.Run(name, func(t *testing.T) {
			var pages, comps []transpile.HostTemplate
			var islands []transpile.HostIsland
			if st, err := os.Stat(filepath.Join(dir, "islands")); err == nil && st.IsDir() {
				islands = []transpile.HostIsland{}
			}
			filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				src, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				rel, _ := filepath.Rel(dir, path)
				rel = filepath.ToSlash(rel)
				switch {
				case strings.HasPrefix(rel, "islands/"):
					is := transpile.HostIsland{Name: strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel)), File: rel}
					if c, err := tsprops.Read(rel, src, func(q string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, filepath.FromSlash(q))) }); err == nil {
						is.Comp = c
					}
					islands = append(islands, is)
				case !strings.HasSuffix(rel, ".vuka.html"): // a .signals file is its page's, read with it
				case strings.Contains("/"+rel, "/components/"):
					comps = append(comps, transpile.HostTemplate{Name: rel, Src: src})
				default:
					pg := transpile.HostTemplate{Name: rel, Src: src}
					if sig, err := os.ReadFile(strings.TrimSuffix(path, ".vuka.html") + ".signals"); err == nil {
						pg.Signals = strings.Fields(string(sig))
					}
					pages = append(pages, pg)
				}
				return nil
			})
			b, err := transpile.EmitHostIslands(pages, comps, islands)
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

// TestHostIslandRoundTrip: an island node decodes to what it encodes from,
// its optional members left out when empty.
func TestHostIslandRoundTrip(t *testing.T) {
	fb := hostir.Tree{S: []string{"<p>", "</p>"}, D: []hostir.Node{&hostir.Value{P: hostir.Path{"msg"}, Esc: hostir.Text}}}
	in := hostir.Tree{S: []string{"<div>", "</div>"}, D: []hostir.Node{&hostir.Island{
		Name: "Chart", Client: "media", Arg: "(max-width: 600px)",
		Props:  map[string]hostir.Operand{"points": hostir.PathOf("sales"), "title": hostir.Literal("Sales")},
		Events: map[string]string{"onPick": "Pick"}, Once: true, Fallback: &fb,
	}}}
	b, err := hostir.Marshal(&in, "")
	if err != nil {
		t.Fatal(err)
	}
	want := `{"s":["<div>","</div>"],"d":[{"t":"island","name":"Chart","client":"media","arg":"(max-width: 600px)","props":{"points":{"p":["sales"]},"title":{"lit":"Sales"}},"events":{"onPick":"Pick"},"once":true,"fallback":{"s":["<p>","</p>"],"d":[{"t":"v","p":["msg"],"esc":"text"}]},"children":null}]}` + "\n"
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
	var back hostir.Tree
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, in) {
		t.Errorf("round trip: %#v", back.D[0])
	}
	bare := hostir.Tree{S: []string{"", ""}, D: []hostir.Node{&hostir.Island{Name: "Clock", Client: "visible"}}}
	b, _ = hostir.Marshal(&bare, "")
	if got := string(b); got != `{"s":["",""],"d":[{"t":"island","name":"Clock","client":"visible","props":{},"fallback":null,"children":null}]}`+"\n" {
		t.Errorf("bare island: %s", got)
	}
	for _, bad := range []string{`{"t":"island","client":"load"}`, `{"t":"island","name":"X"}`} {
		var tr hostir.Tree
		if json.Unmarshal([]byte(`{"s":["",""],"d":[`+bad+`]}`), &tr) == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}

// TestHostIslandStrategies: every strategy is one the browser runtime arms.
func TestHostIslandStrategies(t *testing.T) {
	got := append([]string(nil), hostir.Strategies...)
	sort.Strings(got)
	if want := []string{"idle", "load", "media", "only", "visible"}; !reflect.DeepEqual(got, want) {
		t.Errorf("strategies %v, want %v", got, want)
	}
}
