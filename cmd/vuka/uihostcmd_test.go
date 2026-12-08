package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// hostApp is a host project like a Python app's: vuka.toml with the app's
// settings, pages/ and the script, no go.mod.
func hostApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "vuka.toml"), "[server]\naddr = \"127.0.0.1:8000\"\n")
	writeFile(t, filepath.Join(dir, "app.py"), "import vuka\n")
	writeFile(t, filepath.Join(dir, "pages/index.vuka.html"), "<script lang=\"python\">\nimport vuka\n</script>\n\n<main></main>\n")
	return dir
}

func TestUIInitHost(t *testing.T) {
	dir := hostApp(t)
	out := mustUI(t, dir, "init", "--offline")
	for _, w := range []string{"wrote styles/app.css: the design tokens\n", "wrote vuka.toml: [ui]\n", "\t<ui.Button>Save</ui.Button>\n"} {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "cn.go") || exists(dir, "components/ui/cn.go") {
		t.Errorf("a host project got cn.go:\n%s", out)
	}
	tokens, _ := registryFS.ReadFile("registry/styles/default.css")
	if css := read(t, filepath.Join(dir, "styles/app.css")); css != "@import \"tailwindcss\";\n\n"+string(tokens) {
		t.Errorf("the stylesheet:\n%s", css)
	}
	css := read(t, filepath.Join(dir, "styles/app.css"))
	for _, w := range []string{"--color-primary: var(--primary);", ":root {\n  --radius: 0.625rem;", ":root[data-theme=\"dark\"] {\n  --background: oklch(0.145 0 0);"} {
		if !strings.Contains(css, w) {
			t.Errorf("the stylesheet lacks %q", w)
		}
	}
	if toml, want := read(t, filepath.Join(dir, "vuka.toml")), "[server]\naddr = \"127.0.0.1:8000\"\n\n[ui]\nstyle = \"default\"\ncomponents = \"components/ui\"\npackage = \"ui\"\ncss = \"styles/app.css\"\n"; toml != want {
		t.Errorf("vuka.toml:\n%s", toml)
	}

	// Again: nothing changes; -f writes the tokens again in place.
	before := snapshot(t, dir)
	if out := mustUI(t, dir, "init", "--offline"); out != "styles/app.css has the design tokens (-f writes them again)\nvuka.toml has [ui]\n" {
		t.Errorf("init again said:\n%s", out)
	}
	if after := snapshot(t, dir); !maps.Equal(before, after) {
		t.Error("init again changed the app")
	}
	writeFile(t, filepath.Join(dir, "styles/app.css"), strings.Replace(css, "--primary: oklch(0.205 0 0);", "--primary: red;", 1)+"\n.mine {}\n")
	mustUI(t, dir, "init", "--offline", "-f")
	if got := read(t, filepath.Join(dir, "styles/app.css")); got != css+"\n.mine {}\n" {
		t.Errorf("init -f:\n%s", got)
	}

	// The app's own stylesheet (app.css beside the script) and directory.
	dir = hostApp(t)
	writeFile(t, filepath.Join(dir, "app.css"), "@import \"tailwindcss\";\n\nbody {}\n")
	mustUI(t, dir, "init", "--offline", "--dir", "components/design")
	has(t, filepath.Join(dir, "vuka.toml"), "components = \"components/design\"\npackage = \"design\"\ncss = \"app.css\"\n")
	has(t, filepath.Join(dir, "app.css"), "@import \"tailwindcss\";\n\n/* vuka ui: the design tokens", "\nbody {}\n")

	for args, msg := range map[string]string{
		"init --package kit":           "a host project's components are named by their directory, components/design",
		"init --dir components/My-Kit": "--dir components/My-Kit: its name, which names the components' tags, is lower case letters and digits",
		"upgrade":                      "vuka ui upgrade is a Go app's",
		"add shadcn-templ/button":      "its components are Go packages",
	} {
		if _, err := runUI(t, dir, strings.Fields(args+" --offline")...); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("vuka ui %s: %v, want …%s…", args, err, msg)
		}
	}
}

func TestUIAddHost(t *testing.T) {
	goldens, err := filepath.Abs("testdata/uihost/components")
	if err != nil {
		t.Fatal(err)
	}
	dir := hostApp(t)
	if _, err := runUI(t, dir, "add", "--offline", "button"); err == nil || !strings.Contains(err.Error(), "run vuka ui init first") {
		t.Errorf("add before init: %v", err)
	}
	mustUI(t, dir, "init", "--offline")
	out := mustUI(t, dir, "add", "--offline", "button", "card", "label", "input")
	for _, w := range []string{"wrote components/ui/button.vuka.html\n", "wrote components/ui/card.vuka.html\n", "wrote components/ui/input.vuka.html\n", "wrote components/ui/label.vuka.html\n",
		"\t<ui.Button variant=\"outline\" class=\"w-full\">Save</ui.Button>\n"} {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "cn") {
		t.Errorf("add wrote the class merge:\n%s", out)
	}
	files := snapshot(t, filepath.Join(dir, "components"))
	if len(files) != 4 {
		t.Errorf("components/: %v", hostKeys(files))
	}
	var comps []transpile.HostTemplate
	for name, src := range files {
		want, err := os.ReadFile(filepath.Join(goldens, name))
		if err != nil || string(want) != src {
			t.Errorf("%s isn't the conversion's (testdata/uihost/components/%s):\n%s", name, name, src)
		}
		if strings.Contains(src, "<script") || strings.Contains(src, "cn(") {
			t.Errorf("%s isn't markup alone:\n%s", name, src)
		}
		comps = append(comps, transpile.HostTemplate{Name: "components/" + name, Src: []byte(src)})
	}
	page := `<form><ui.Label for="q">Search</ui.Label><ui.Input id="q" name="q" class="h-10"/><ui.Button type="submit" variant="outline" class="w-full">Go</ui.Button></form>`
	if _, err := transpile.EmitHost([]transpile.HostTemplate{{Name: "pages/index.vuka.html", Src: []byte(page)}}, comps); err != nil {
		t.Errorf("a page using them: %v", err)
	}

	// Again: up to date. An edited copy is the app's: add prints the
	// difference and fails, diff shows it, -f takes the registry's.
	if out := mustUI(t, dir, "add", "--offline", "button"); out != "components/ui/button.vuka.html is up to date\n" {
		t.Errorf("add again said:\n%s", out)
	}
	button := filepath.Join(dir, "components/ui/button.vuka.html")
	orig := read(t, button)
	writeFile(t, button, strings.Replace(orig, "rounded-md text-sm", "rounded-full text-sm", 1))
	out, err = runUI(t, dir, "add", "--offline", "button")
	if err == nil || !strings.Contains(err.Error(), "components/ui/button.vuka.html differs from the registry's") || !strings.Contains(out, "-  class={\"inline-flex shrink-0 items-center justify-center gap-2 whitespace-nowrap rounded-full") {
		t.Errorf("add over an edited copy: %v\n%s", err, out)
	}
	if out := mustUI(t, dir, "diff", "--offline"); !strings.Contains(out, "+++ components/ui/button.vuka.html") || !strings.Contains(out, "vuka ui add -f button takes the registry's") {
		t.Errorf("diff:\n%s", out)
	}
	mustUI(t, dir, "add", "--offline", "-f", "button")
	if read(t, button) != orig {
		t.Error("add -f didn't take the registry's")
	}
	if out := mustUI(t, dir, "diff", "--offline", "button", "card"); out != "button, card: the same as the registry's\n" {
		t.Errorf("diff after -f:\n%s", out)
	}

	// A component the conversion can't express, with no host copy of its
	// own, has none yet.
	for name, msg := range map[string]string{
		"skeleton": "skeleton has no copy for a host project yet",
	} {
		if _, err := runUI(t, dir, "add", "--offline", name); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("add %s: %v, want …%s…", name, err, msg)
		}
	}
}

func hostKeys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestUIAddHostScripted: dialog, dropdown-menu and tabs have a host copy of
// their own (the index's host files), written as they are with their tags
// naming the project's directory; they compile as a build's components with
// the params a host declares for them, a page using them too.
func TestUIAddHostScripted(t *testing.T) {
	dir := hostApp(t)
	mustUI(t, dir, "init", "--offline", "--dir", "components/kit")
	out := mustUI(t, dir, "add", "--offline", "dialog", "dropdown-menu", "tabs")
	for _, w := range []string{"wrote components/kit/button.vuka.html\n", "wrote components/kit/dialog.vuka.html\n", "wrote components/kit/dropdown_menu.vuka.html\n", "wrote components/kit/dropdown_item.vuka.html\n",
		"wrote components/kit/tabs.vuka.html\n", "wrote components/kit/tabs_list.vuka.html\n", "wrote components/kit/tabs_trigger.vuka.html\n", "wrote components/kit/tabs_content.vuka.html\n"} {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	params := map[string][]transpile.HostParam{
		"dialog":        {{Name: "Show", Type: "signal"}, {Name: "ID", Type: "string"}, {Name: "Title", Type: "string"}, {Name: "Description", Type: "string"}, {Name: "Class", Type: "string"}, {Name: "Footer", Type: "slot", Slot: &transpile.HostSlot{Kind: 'n'}}},
		"dropdown_menu": {{Name: "Show", Type: "signal"}, {Name: "Class", Type: "string"}, {Name: "Trigger", Type: "slot", Slot: &transpile.HostSlot{Kind: 'n'}}},
		"dropdown_item": {{Name: "Disabled", Type: "bool"}, {Name: "Destructive", Type: "bool"}},
		"tabs":          {{Name: "Class", Type: "string"}},
		"tabs_list":     {{Name: "Class", Type: "string"}},
		"tabs_trigger":  {{Name: "Value", Type: "signal"}, {Name: "Name", Type: "string"}, {Name: "Disabled", Type: "bool"}, {Name: "Class", Type: "string"}},
		"tabs_content":  {{Name: "Value", Type: "signal"}, {Name: "Name", Type: "string"}, {Name: "Class", Type: "string"}},
	}
	var comps []transpile.HostTemplate
	for _, name := range []string{"button", "dialog", "dropdown_menu", "dropdown_item", "tabs", "tabs_list", "tabs_trigger", "tabs_content"} {
		src := read(t, filepath.Join(dir, "components/kit", name+".vuka.html"))
		if strings.Contains(src, "<design.") || strings.Contains(src, "</design.") {
			t.Errorf("%s names the registry's directory, not the project's:\n%s", name, src)
		}
		comps = append(comps, transpile.HostTemplate{Name: "components/kit/" + name + ".vuka.html", Src: []byte(src), Params: params[name]})
	}
	page := `<main>
  <button onClick={open = true}>Add</button>
  <kit.Dialog show={open} id="d" title="Add scale" description="Name it."><p>hi</p><slot:footer><kit.Button onClick={open = false}>Cancel</kit.Button></slot:footer></kit.Dialog>
  <kit.DropdownMenu show={menu}>
    <slot:trigger>Options</slot:trigger>
    <kit.DropdownItem onClick={n = 1}>Edit</kit.DropdownItem>
    <kit.DropdownItem destructive onClick={n = 2}>Delete</kit.DropdownItem>
  </kit.DropdownMenu>
  <kit.Tabs>
    <kit.TabsList>
      <kit.TabsTrigger value={tab} name="account">Account</kit.TabsTrigger>
      <kit.TabsTrigger value={tab} name="password" disabled>Password</kit.TabsTrigger>
    </kit.TabsList>
    <kit.TabsContent value={tab} name="account">Account panel</kit.TabsContent>
    <kit.TabsContent value={tab} name="password">Password panel</kit.TabsContent>
  </kit.Tabs>
  <button onClick={tab = "password"}>Change the password</button>
</main>`
	b, err := transpile.EmitHost([]transpile.HostTemplate{{Name: "pages/index.vuka.html", Src: []byte(page), Signals: []string{"open", "menu", "n", "tab"}}}, comps)
	if err != nil {
		t.Fatalf("a page using them: %v", err)
	}
	for _, name := range []string{"kit.Dialog", "kit.DropdownMenu", "kit.TabsTrigger"} {
		if !hasComponent(b, name) {
			t.Errorf("no component %s compiled", name)
		}
	}
	for _, name := range []string{"dialog", "dropdown_menu"} {
		if sc := extractBrowserScript("components/kit/"+name+".vuka.html", []byte(read(t, filepath.Join(dir, "components/kit", name+".vuka.html")))); sc == nil || sc.scope != "kit."+strings.ReplaceAll(name, "_", "") {
			t.Errorf("%s: its script's scope is %v", name, sc)
		}
	}
	// Again: up to date, and diff agrees.
	if out := mustUI(t, dir, "diff", "--offline", "tabs", "dialog"); !strings.Contains(out, "the same as the registry's") {
		t.Errorf("diff:\n%s", out)
	}
}

func hasComponent(b *transpile.HostBuild, name string) bool {
	for _, c := range b.Components {
		if c.Name == name {
			return true
		}
	}
	return false
}
