package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// atRe strips the nodes' "at" positions ("file:line"), which carry the
// test's temporary paths: TestIRCmdAt checks them on their own.
var atRe = regexp.MustCompile(`,"at":"[^"]*"`)

func stripAt(s string) string { return atRe.ReplaceAllString(s, "") }

// TestIRCmd: vuka ir prints a template's IR, and a construct outside it as
// the error naming it.
func TestIRCmd(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "counter.vuka.html")
	os.WriteFile(ok, []byte("<p>{count}</p>\n<button onClick={Add(1)}>+1</button>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{"-compact", ok}, &out); err != nil {
		t.Fatal(err)
	}
	want := `{"s":["<p>","</p><button",">+1</button>"],"d":[{"t":"v","p":["count"],"esc":"text"},{"t":"send","event":"Add","on":"click","args":[{"lit":1}]}]}` + "\n"
	if stripAt(out.String()) != want {
		t.Errorf("got %s want %s", out.String(), want)
	}
	bad := filepath.Join(dir, "card.vuka.html")
	os.WriteFile(bad, []byte("<div>\n  <Badge/>\n</div>\n"), 0o644)
	err := irCmd([]string{bad}, &out)
	if err == nil || !strings.Contains(err.Error(), "card.vuka.html:2:3: <Badge> names no component of the host build") {
		t.Errorf("got %v", err)
	}
	shell := filepath.Join(dir, "shell.vuka.html")
	os.WriteFile(shell, []byte(`<div class="shell"><header>{title}</header><main>{children}</main></div>`+"\n"), 0o644)
	out.Reset()
	if err := irCmd([]string{"-compact", "-layout", shell}, &out); err != nil {
		t.Fatal(err)
	}
	want = `{"s":["<div class=\"shell\"><header>","</header><main>","</main></div>"],"d":[{"t":"v","p":["title"],"esc":"text"},{"t":"slot"}]}` + "\n"
	if stripAt(out.String()) != want {
		t.Errorf("layout: got %s want %s", out.String(), want)
	}
	if err := irCmd([]string{"x.vuka"}, &out); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("got %v", err)
	}
}

// TestIRCmdComponents: a page's component tags resolve against the nearest
// components directory; a component's file prints its declaration, and no
// file every component's.
func TestIRCmdComponents(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "components"), 0o755)
	os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	card := filepath.Join(dir, "components", "card.vuka.html")
	os.WriteFile(card, []byte("<div>{title}{children}</div>\n"), 0o644)
	page := filepath.Join(dir, "pages", "index.vuka.html")
	os.WriteFile(page, []byte("<components.Card title={t}>hi</components.Card>\n"), 0o644)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-compact", page}, `{"s":["",""],"d":[{"t":"call","component":"components.Card","args":{"title":{"p":["t"]}},"children":{"s":["hi"],"d":[]},"deps":["t"]}]}`},
		{[]string{"-compact", card}, `{"name":"components.Card","params":[{"name":"title","kind":"any"}],"children":true,"ir":{"s":["<div>","","</div>"],"d":[{"t":"v","p":["title"],"esc":"text"},{"t":"children"}]}}`},
		{[]string{"-compact", "-components", filepath.Join(dir, "components")}, `[{"name":"components.Card","params":[{"name":"title","kind":"any"}],"children":true,"ir":{"s":["<div>","","</div>"],"d":[{"t":"v","p":["title"],"esc":"text"},{"t":"children"}]}}]`},
	} {
		var out strings.Builder
		if err := irCmd(c.args, &out); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if stripAt(out.String()) != c.want+"\n" {
			t.Errorf("%v: got %s want %s", c.args, out.String(), c.want)
		}
	}
	os.WriteFile(page, []byte("<components.Card titel={t}/>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{page}, &out); err == nil || !strings.Contains(err.Error(), "did you mean title?") {
		t.Errorf("got %v", err)
	}
}

// TestIRCmdContext: -context gives the template variables, -state the
// page's fields: a page reads both by name, a layout and a component the
// variables, and a member a variable doesn't give or a name that is
// neither is an error.
func TestIRCmdContext(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "index.vuka.html")
	os.WriteFile(page, []byte("<h1>{site.title}</h1><p>{count} {request.path}</p>\n"), 0o644)
	ctx := `[{"name":"site","fields":["title"]}]`
	var out strings.Builder
	if err := irCmd([]string{"-compact", "-context", ctx, "-state", "count", page}, &out); err != nil {
		t.Fatal(err)
	}
	want := `{"s":["<h1>","</h1><p>"," ","</p>"],"d":[{"t":"v","p":["site","title"],"esc":"text"},{"t":"v","p":["count"],"esc":"text"},{"t":"v","p":["request","path"],"esc":"text"}]}` + "\n"
	if stripAt(out.String()) != want {
		t.Errorf("got %s want %s", out.String(), want)
	}
	file := filepath.Join(dir, "context.json")
	os.WriteFile(file, []byte(ctx), 0o644)
	err := irCmd([]string{"-context", "@" + file, "-state", "site", page}, &out)
	if err == nil || !strings.Contains(err.Error(), "count: count is no field of the page's state and no template variable") {
		t.Errorf("an unknown name: %v", err)
	}
	if err := irCmd([]string{"-context", ctx, "-state", "", page}, &out); err == nil || !strings.Contains(err.Error(), "count: count is no field") {
		t.Errorf("-state \"\", a page with no fields: %v", err)
	}
	os.WriteFile(page, []byte("<h1>{site.titel}</h1>\n"), 0o644)
	if err := irCmd([]string{"-context", ctx, page}, &out); err == nil || !strings.Contains(err.Error(), "site.titel: the template variable site has no field titel") {
		t.Errorf("a member: %v", err)
	}
	for _, bad := range [][]string{
		{"-context", `[{"name":"page"}]`, page},
		{"-context", `[{"name":"site"},{"name":"site"}]`, page},
		{"-context", `{"name":"site"}`, page},
		{"-state", "count", page},
	} {
		if err := irCmd(bad, &out); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// TestIRCmdSignals: -signals names the page's signals, which its markup
// reads in bindings and writes in on… attributes; a layout or a component
// has none, and a name is a field's, once.
func TestIRCmdSignals(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "panel.vuka.html")
	os.WriteFile(page, []byte("<button onClick={open = !open}>menu</button>\n<nav hidden={!open}>…</nav>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{"-compact", "-signals", "open, tab", page}, &out); err != nil {
		t.Fatal(err)
	}
	want := `{"s":["<button",">menu</button><nav",">…</nav>"],"d":[{"t":"js","on":"click","ops":[["state_toggle",{"sig":["open"]}]]},{"t":"battr","name":"hidden","x":{"op":"!","args":[{"sig":["open"]}]}}]}` + "\n"
	if stripAt(out.String()) != want {
		t.Errorf("got %s want %s", out.String(), want)
	}
	if err := irCmd([]string{page}, &out); err == nil || !strings.Contains(err.Error(), "isn't a signal") {
		t.Errorf("without -signals: got %v", err)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-signals", "open", "-layout", page}, "a layout or a component has none"},
		{[]string{"-signals", "open,open", page}, "open twice"},
		{[]string{"-signals", "a-b", page}, `"a-b" isn't a field's name`},
	} {
		if err := irCmd(c.args, &out); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: got %v, want %q", c.args, err, c.want)
		}
	}
}

// TestIRCmdCtx: ctx, the signed-in visitor, compiles with or without
// -context — ctx.can as the operation can — and is a name nothing else
// takes: a variable or a page's field named ctx is E0394.
func TestIRCmdCtx(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "index.vuka.html")
	os.WriteFile(page, []byte("if ctx.can(\"orders.read\") {\n  <p>{ctx.user.name}</p>\n}\n"), 0o644)
	want := `{"s":["",""],"d":[{"t":"if","c":{"op":"can","args":[{"lit":"orders.read"}]},"then":{"s":["<p>","</p>"],"d":[{"t":"v","p":["ctx","user","name"],"esc":"text"}]},"else":null}]}` + "\n"
	for _, args := range [][]string{{"-compact", page}, {"-compact", "-context", `[{"name":"site"}]`, "-state", "", page}} {
		var out strings.Builder
		if err := irCmd(args, &out); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		if stripAt(out.String()) != want {
			t.Errorf("%q: got %s want %s", args, out.String(), want)
		}
	}
	var out strings.Builder
	if err := irCmd([]string{"-context", `[{"name":"ctx"}]`, page}, &out); err == nil || !strings.Contains(err.Error(), "ctx is the engine's template built-in") {
		t.Errorf("a variable named ctx: %v", err)
	}
	if err := irCmd([]string{"-context", `[]`, "-state", "ctx", page}, &out); err == nil || !strings.Contains(err.Error(), "the page's state declares a field ctx") {
		t.Errorf("a field named ctx: %v", err)
	}
}

// TestIRCmdAt: value, concat and for nodes carry "at" — the template's
// file and line — which the engine names in its render errors.
func TestIRCmdAt(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "tags.vuka.html")
	os.WriteFile(page, []byte("<ul>\n  for _, n := range names {\n    <li key={n}>{n}</li>\n  }\n</ul>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{"-compact", page}, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{`"key":[]`, `"at":"` + page + `:2"`, `"at":"` + page + `:3"`} {
		if !strings.Contains(got, want) {
			t.Errorf("got %s, lacks %s", got, want)
		}
	}
}

// TestIRCmdImports: -imports names the modules a non-Go host's markup may
// call; a call compiles to a call expression named by the path and the member.
func TestIRCmdImports(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "price.vuka.html")
	os.WriteFile(page, []byte("<p>{money.format(fee, \"TZS\")} {wf.label(state)}</p>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{"-compact", "-imports", "app.money,wf=app.workflow", page}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"call":"app.money.format"`, `"call":"app.workflow.label"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %s in %s", want, out.String())
		}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-imports", "a.b,c.b", page}, "b twice"},
		{[]string{"-imports", "a-b=x", page}, `isn't a name=path`},
		{[]string{"-imports", "app.money", "-layout", page}, "a layout or a component has none"},
	} {
		if err := irCmd(c.args, &out); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: got %v, want %q", c.args, err, c.want)
		}
	}
}

// TestIRCmdLive: -live names live components: a page's tag places one by a
// call with its key, and its own file prints its tree, which reads its state.
func TestIRCmdLive(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "components"), 0o755)
	os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	comp := filepath.Join(dir, "components", "counter.vuka.html")
	os.WriteFile(comp, []byte("<button onClick={inc}>{_n} of {start}</button>\n"), 0o644)
	page := filepath.Join(dir, "pages", "index.vuka.html")
	os.WriteFile(page, []byte("<main><components.Counter start={5} key=\"a\"/></main>\n"), 0o644)
	live := `[{"name":"components.Counter","params":[{"name":"start","type":"int"}]}]`
	var out strings.Builder
	if err := irCmd([]string{"-compact", "-live", live, comp}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `{"t":"send","event":"inc"`) || !strings.Contains(out.String(), `"p":["_n"]`) {
		t.Errorf("component: %s", out.String())
	}
	out.Reset()
	if err := irCmd([]string{"-compact", "-live", live, page}, &out); err != nil {
		t.Fatal(err)
	}
	if want := `"t":"call","component":"components.Counter","args":{"start":{"lit":5}},"children":null,"key":{"lit":"a"}`; !strings.Contains(out.String(), want) {
		t.Errorf("page: missing %s in %s", want, out.String())
	}
	if err := irCmd([]string{"-live", `[{"name":"components.Nope"}]`, page}, &out); err == nil || !strings.Contains(err.Error(), "no component components.Nope") {
		t.Errorf("unknown: got %v", err)
	}
}

// TestIRCmdMethods: -methods names the page's computed methods, which its
// markup calls like functions.
func TestIRCmdMethods(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "p.vuka.html")
	os.WriteFile(page, []byte("<p>{label(true)} {total()}</p>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{"-compact", "-methods", "label,total", page}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"call":"label","self":true`, `"call":"total","self":true`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %s in %s", want, out.String())
		}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-methods", "a,a", page}, "a twice"},
		{[]string{"-methods", "a-b", page}, `isn't a method's name`},
		{[]string{"-methods", "a", "-layout", page}, "a layout or a component has none"},
	} {
		if err := irCmd(c.args, &out); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: got %v, want %q", c.args, err, c.want)
		}
	}
}
