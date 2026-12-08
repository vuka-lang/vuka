package vuka

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// The registry's host copies (vuka ui add dialog dropdown-menu tabs), run
// as an embedded app runs them: their templates as written, their scripts
// built by vuka islands -templates, a struct beside each for the params
// an embedded component declares.

type Dialog struct {
	Component
	Show        State[bool]
	ID          string
	Title       string
	Description string
	Class       string
	Footer      Node
}

type Button struct {
	Component
	ID       string
	Variant  string
	Size     string
	Type     string
	Disabled bool
	Class    string
}

type DropdownMenu struct {
	Component
	Show    State[bool]
	Class   string
	Trigger Node
}

type DropdownItem struct {
	Component
	Disabled    bool
	Destructive bool
}

type Tabs struct {
	Component
	Class string
}

type TabsList struct {
	Component
	Class string
}

type TabsTrigger struct {
	Component
	Value    State[string]
	Name     string
	Disabled bool
	Class    string
}

type TabsContent struct {
	Component
	Value State[string]
	Name  string
	Class string
}

type RegPage struct {
	Page
	open State[bool]
	menu State[bool]
	tab  State[string] `default:"\"account\""`
	Pick string
}

func (p *RegPage) Choose() error { p.Pick = "chosen"; return nil }

// kitFiles is the registry's host files as a project of the package kit has
// them, with the vendored button the menu's trigger.
func kitFiles(t *testing.T) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{
		"regpage.vuka.html": {Data: []byte(`<main>
  <button class="add" onClick={open = true}>Add</button>
  <kit.Dialog show={open} id="d" title="Add scale" description="Name it."><input class="first"/><slot:footer><button class="cancel" onClick={open = false}>Cancel</button></slot:footer></kit.Dialog>
  <kit.DropdownMenu show={menu}>
    <slot:trigger>Options</slot:trigger>
    <kit.DropdownItem class="edit" onClick={Choose()}>Edit</kit.DropdownItem>
    <kit.DropdownItem class="del" destructive>Delete</kit.DropdownItem>
  </kit.DropdownMenu>
  <p class="pick">{Pick}</p>
  <kit.Tabs>
    <kit.TabsList>
      <kit.TabsTrigger value={tab} name="account" class="t-account">Account</kit.TabsTrigger>
      <kit.TabsTrigger value={tab} name="password" class="t-password">Password</kit.TabsTrigger>
    </kit.TabsList>
    <kit.TabsContent value={tab} name="account" class="p-account">Account panel</kit.TabsContent>
    <kit.TabsContent value={tab} name="password" class="p-password">Password panel</kit.TabsContent>
  </kit.Tabs>
</main>`)},
	}
	for _, n := range []string{"dialog", "dropdown_menu", "dropdown_item", "tabs", "tabs_list", "tabs_trigger", "tabs_content"} {
		b, err := os.ReadFile("../cmd/vuka/registry/host/" + n + ".vuka.html")
		if err != nil {
			t.Fatal(err)
		}
		src := strings.ReplaceAll(string(b), "design.", "kit.")
		fsys["components/kit/"+strings.ReplaceAll(n, "_", "-")+".vuka.html"] = &fstest.MapFile{Data: []byte(src)}
	}
	// the vendored button, as vuka ui add converts it: its params are read
	// in lower case, which the struct's fields name in any case
	b, err := os.ReadFile("../cmd/vuka/testdata/uihost/components/ui/button.vuka.html")
	if err != nil {
		t.Fatal(err)
	}
	fsys["components/kit/button.vuka.html"] = &fstest.MapFile{Data: b}
	return fsys
}

func builtKit(t *testing.T, fsys fstest.MapFS) string {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "vuka")
	if out, err := exec.Command("go", "build", "-C", "../cmd/vuka", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Skipf("the vuka command doesn't build here: %v\n%s", err, out)
	}
	for name, f := range fsys {
		p := filepath.Join(root, "templates", filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bin, "islands", "-templates", "templates", "-o", "built")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("vuka islands: %v\n%s", err, out)
	}
	return filepath.Join(root, "built")
}

func TestRegistryHostCopies(t *testing.T) {
	fsys := kitFiles(t)
	srv := sigServer(t, fsys, &RegPage{}, "/regpage", Components(&Button{}, &Dialog{}, &DropdownMenu{}, &DropdownItem{}, &Tabs{}, &TabsList{}, &TabsTrigger{}, &TabsContent{}), Islands(builtKit(t, fsys)))
	tb := sigTab(t, srv.URL+"/regpage")
	mounted := func(scope string) string {
		return `!!document.querySelector('[data-vk-s="` + scope + `"]')`
	}
	tb.wait(mounted("kit.dialog") + ` && ` + mounted("kit.dropdownmenu"))

	// Dialog: hidden, the button shows it and focuses its first control,
	// Escape and the backdrop hide it and give the focus back; no frames.
	tb.wait(`document.querySelector("dialog").hidden`)
	tb.eval(`document.querySelector(".add").focus(); document.querySelector(".add").click()`)
	tb.wait(`!document.querySelector("dialog").hidden && document.activeElement.className == "first"`)
	if tb.str(`document.querySelector("dialog").getAttribute("aria-labelledby")`) != "d-title" || tb.str(`!!document.getElementById("d-title")`) != "true" {
		t.Error("the dialog isn't labelled by its title")
	}
	tb.eval(`document.querySelector("dialog").dispatchEvent(new KeyboardEvent("keydown", {key: "Escape", bubbles: true}))`)
	tb.wait(`document.querySelector("dialog").hidden && document.activeElement.className == "add"`)
	tb.eval(`document.querySelector(".add").click()`)
	tb.wait(`!document.querySelector("dialog").hidden`)
	tb.eval(`document.querySelector(".cancel").click()`)
	tb.wait(`document.querySelector("dialog").hidden`)

	// Dropdown: the trigger shows the menu and focuses its first item, the
	// arrows move, a click outside hides it, an item's click runs its
	// handler on the host and hides it.
	tb.wait(`document.querySelector('[role=menu]').hidden`)
	tb.eval(`document.querySelector("[aria-haspopup=menu]").click()`)
	tb.wait(`!document.querySelector('[role=menu]').hidden && document.activeElement.classList.contains("edit") && document.querySelector("[aria-haspopup=menu]").getAttribute("aria-expanded") == "true"`)
	tb.eval(`document.activeElement.dispatchEvent(new KeyboardEvent("keydown", {key: "ArrowDown", bubbles: true}))`)
	tb.wait(`document.activeElement.classList.contains("del")`)
	tb.eval(`document.body.dispatchEvent(new PointerEvent("pointerdown", {bubbles: true}))`)
	tb.wait(`document.querySelector('[role=menu]').hidden`)
	tb.eval(`document.querySelector("[aria-haspopup=menu]").click()`)
	tb.wait(`!document.querySelector('[role=menu]').hidden`)
	tb.eval(`document.querySelector(".edit").click()`)
	tb.wait(`document.querySelector(".pick").textContent == "chosen" && document.querySelector('[role=menu]').hidden`)

	// Tabs: the first is shown by the page's state, a trigger switches in
	// the browser with no round trip.
	tb.wait(`!document.querySelector(".p-account").hidden && document.querySelector(".p-password").hidden && document.querySelector(".t-account").getAttribute("aria-selected") == "true"`)
	tb.eval(`window.__frames = 0; document.querySelector(".t-password").click()`)
	tb.wait(`document.querySelector(".p-account").hidden && !document.querySelector(".p-password").hidden && document.querySelector(".t-password").getAttribute("aria-selected") == "true" && document.querySelector(".t-account").getAttribute("aria-selected") == "false"`)
	if n := tb.str(`window.__frames`); n != "0" {
		t.Fatalf("switching a tab sent %s frames", n)
	}
}

type FallButton struct {
	Component
}

type FallMenu struct {
	Page
	open State[bool]
}

var fallStateFS = fstest.MapFS{
	"fallmenu.vuka.html": {Data: []byte(`<main>
  <components.FallButton onClick={open = !open} aria-haspopup="menu" aria-expanded={open}>Options</components.FallButton>
</main>`)},
	"components/fall-button.vuka.html": {Data: []byte(`<button class="btn" type="button" forward>{children}</button>`)},
}

// normBinding is the attribute binding a state a tag passes on to the
// forward element is, with the state's key and the runtime's own members
// left out; TestFallthroughStateBuild (cmd/vuka) has the same line of full
// vuka's.
func normBinding(html string) string {
	s := regexp.MustCompile(`aria-expanded="[^"]*" data-vk-b-aria-expanded="[^"]*"`).FindString(html)
	s = regexp.MustCompile(`&#34;s&#34;:&#34;[^&]*&#34;`).ReplaceAllString(s, `S`)
	return regexp.MustCompile(`,&#34;(sy|n)&#34;:(1|&#34;[^&]*&#34;)`).ReplaceAllString(s, ``)
}

// A state a tag passes on to a component's forward element is a browser
// binding on it, as full vuka writes it.
func TestFallthroughStateBinding(t *testing.T) {
	srv := sigServer(t, fallStateFS, &FallMenu{}, "/fallmenu", Components(&FallButton{}))
	got := normBinding(getPage(t, srv.URL+"/fallmenu"))
	const want = `aria-expanded="false" data-vk-b-aria-expanded="{&#34;i&#34;:false,S}"`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
