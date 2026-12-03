package main

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// TestUIHostComponents: each registry component converts to a host
// template component (testdata/uihost/components/ui, the goldens; -update
// rewrites them), or says why it can't; the converted ones compile as a
// host build's components, and the parity page using them compiles
// against them (testdata/uihost/build.ir.json: the IR vuka-lang/ui's
// parity test renders).
func TestUIHostComponents(t *testing.T) {
	entries, err := registryFS.ReadDir("registry/ui")
	if err != nil {
		t.Fatal(err)
	}
	var comps []transpile.HostTemplate
	var unsupported []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".vuka.html") {
			continue
		}
		src, err := registryFS.ReadFile(path.Join("registry/ui", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		conv, err := hostComponent(e.Name(), withPackage(src, "design", "ui"))
		if err != nil {
			unsupported = append(unsupported, e.Name()+": "+err.Error())
			continue
		}
		name := "components/ui/" + e.Name()
		hostGolden(t, filepath.Join("testdata/uihost", name), conv.src)
		comps = append(comps, transpile.HostTemplate{Name: name, Src: conv.src})
	}
	hostGolden(t, "testdata/uihost/unsupported.txt", []byte(strings.Join(unsupported, "\n")+"\n"))
	for _, want := range []string{"alert", "badge", "button", "card", "input", "label"} {
		if !slices.ContainsFunc(comps, func(c transpile.HostTemplate) bool { return c.Name == "components/ui/"+want+".vuka.html" }) {
			t.Errorf("%s has no host copy", want)
		}
	}
	page, err := os.ReadFile("testdata/uihost/pages/index.vuka.html")
	if err != nil {
		t.Fatal(err)
	}
	b, err := transpile.EmitHost([]transpile.HostTemplate{{Name: "pages/index.vuka.html", Src: page}}, comps)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := hostir.MarshalComponents(b.Components, "  ")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := hostir.Marshal(b.Pages["pages/index.vuka.html"], "  ")
	if err != nil {
		t.Fatal(err)
	}
	hostGolden(t, "testdata/uihost/build.ir.json", []byte(`{"page": `+string(tree)+`, "templates": `+string(cs)+"}\n"))
}

// hostGolden compares got with the file at name, or writes it with -update.
func hostGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	if *updateFiles {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("%v (go test -run %s -update writes it)", err, t.Name())
	}
	if string(want) != string(got) {
		t.Errorf("%s differs (go test -run %s -update):\n%s", name, t.Name(), got)
	}
}
