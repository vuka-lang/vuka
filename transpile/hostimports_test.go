package transpile

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

func irOf(t *testing.T, src string) string {
	t.Helper()
	b0, err := EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", Src: []byte(src), GoHost: true}}, nil)
	if err != nil {
		t.Fatalf("%v", err)
	}
	b, err := hostir.Marshal(b0.Pages["pages/counter.vuka.html"], "")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func irErr(t *testing.T, src string) string {
	t.Helper()
	_, err := EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", Src: []byte(src), GoHost: true}}, nil)
	if err == nil {
		t.Fatal("compiled")
	}
	return err.Error()
}

const importsHead = "<script lang=\"go\">\nimport (\n\t\"strings\"\n\twf \"app/workflow\"\n\t\"app/money/v2\"\n)\n</script>\n"

func TestHostImportsCompileToCalls(t *testing.T) {
	got := irOf(t, importsHead+`<h1>{strings.ToUpper(Title)}</h1><p>{money.New(Fee).Format("TZS")} {wf.Open} {money.New(1).Cents} {wf.Label(App.State, 2) + "!"}</p>`)
	for _, want := range []string{
		`{"call":"strings.ToUpper","args":[{"p":["Title"]}]}`,
		`{"call":"app/money/v2.New","args":[{"p":["Fee"]}],"then":[{"method":"Format","args":[{"lit":"TZS"}]}]}`,
		`{"call":"app/workflow.Open","args":[]}`,
		`"then":[{"field":"Cents"}]`,
		`"op":"+"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s\n%s", want, got)
		}
	}
	var v any
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatal(err)
	}
}

func TestHostImportsInConditionsAndAttributes(t *testing.T) {
	got := irOf(t, "<script lang=\"go\">\nimport \"strings\"\n</script>\n"+`if strings.HasPrefix(Name, "a") { <b title={strings.ToLower(Name)}>x</b> }`)
	if !strings.Contains(got, `strings.HasPrefix`) || !strings.Contains(got, `strings.ToLower`) {
		t.Fatalf("%s", got)
	}
}

func TestHostScriptErrors(t *testing.T) {
	for _, c := range []struct{ src, code, want string }{
		{"<script lang=\"go\">\npackage counter\nimport \"strings\"\n</script>\n<p>{strings.ToUpper(a)}</p>", "E0395", "embed markup has no package: remove `package counter`; this page's Go is its struct, in the host app's Go"},
		{"<script lang=\"go\">\nimport \"strings\"\nfunc Up() {}\n</script>\n<p>x</p>", "E0396", "embed pages keep their Go in the struct: move `func Up`"},
		{"<script lang=\"go\">\ntype T struct{}\n</script>\n<p>x</p>", "E0396", "move `type T`"},
		{"<script lang=\"go\">\nvar a = 1\n</script>\n<p>x</p>", "E0396", "move `var a`"},
		{"<script lang=\"go\">\nconst a = 1\n</script>\n<p>x</p>", "E0396", "move `const a`"},
		{"<script lang=\"go\">\nimport . \"strings\"\n</script>\n<p>x</p>", "E0397", "dot import"},
		{"<script lang=\"go\">\nimport _ \"embed\"\n</script>\n<p>x</p>", "E0397", "blank import"},
		{"<script lang=\"go\">\nimport \"strings\"\nimport str \"strings\"\nimport \"my/strings\"\n</script>\n<p>x</p>", "E0398", "strings is imported twice"},
	} {
		got := irErr(t, c.src)
		if !strings.Contains(got, c.want) || !strings.Contains(codesOf(t, c.src), c.code) {
			t.Errorf("%q: want %s %q, got\n%s", c.src, c.code, c.want, got)
		}
	}
}

func TestHostScriptGoHome(t *testing.T) {
	_, err := EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", GoHome: "`Counter` in handlers/pages",
		Src: []byte("<script lang=\"go\">\npackage x\n</script>\n<p>x</p>")}}, nil)
	if err == nil || !strings.Contains(err.Error(), "this page's Go is `Counter` in handlers/pages") {
		t.Fatalf("%v", err)
	}
}

func TestImportsOnlyScript(t *testing.T) {
	for src, want := range map[string]bool{
		"<script lang=\"go\">\nimport \"strings\"\n</script>\n<p/>":              true,
		"<script lang=\"go\">\n// c\nimport (\n\"a\"\n)\n</script>\n<p/>":        true,
		"<script lang=\"go\">\n</script>\n<p/>":                                  true,
		"<script lang=\"go\">\nimport \"strings\"\n\n</script>\n<p/>":            true,
		"<script lang=\"go\">\nimport \n</script>\n<p/>":                         true,
		"<script lang=\"go\">\npackage p\nimport \"strings\"\n</script>\n<p/>":   false,
		"<script lang=\"go\">\nimport \"strings\"\nfunc F() {}\n</script>\n<p/>": false,
		"<script lang=\"go\">\ntype T struct{}\n</script>\n<p/>":                 false,
		"<p/>": false,
	} {
		if got := ImportsOnlyScript([]byte(src)); got != want {
			t.Errorf("%q: %v", src, got)
		}
	}
}

func codesOf(t *testing.T, src string) string {
	_, err := EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", Src: []byte(src), GoHost: true}}, nil)
	var out []string
	for _, e := range err.(ErrorList) {
		out = append(out, string(e.Code))
	}
	return strings.Join(out, " ")
}

type fakeChecker struct{ seen []HostCheck }

func (f *fakeChecker) CheckImports(map[string]string) map[string]string { return nil }

func (f *fakeChecker) CheckExpr(c HostCheck) []HostDiag {
	f.seen = append(f.seen, c)
	if i := strings.Index(c.Text, "bad"); i >= 0 {
		return []HostDiag{{Off: i, Len: 3, Code: "E0398", Msg: "cannot use bad"}}
	}
	return nil
}

func TestHostImportsAreChecked(t *testing.T) {
	fc := &fakeChecker{}
	src := "<script lang=\"go\">\nimport \"strings\"\n</script>\n<ul>\nfor _, it := range items {\n  <li>{strings.ToUpper(it)}</li>\n}\n</ul>\n<p>{strings.ToUpper(bad)}</p>"
	_, err := EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", Src: []byte(src), Checker: fc}}, nil)
	if err == nil || !strings.Contains(err.Error(), "cannot use bad") || !strings.Contains(err.Error(), ":9:") {
		t.Fatalf("%v", err)
	}
	if len(fc.seen) != 2 || fc.seen[0].Loops[0] != (HostLoop{Value: "it", Range: "items"}) || fc.seen[0].Imports["strings"] != "strings" {
		t.Fatalf("%+v", fc.seen)
	}
}

func TestUnimportedPackageIsAGoHostsError(t *testing.T) {
	src := []byte("<p>{strings.ToUpper(a)}</p>")
	_, err := EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", Src: src, GoHost: true}}, nil)
	if err == nil || !strings.Contains(err.Error(), "strings isn't imported: add `import \"strings\"`") || err.(ErrorList)[0].Code != "E0400" {
		t.Fatalf("%v", err)
	}
	_, err = EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", Src: src}}, nil)
	if err == nil || err.(ErrorList)[0].Code != "E0318" {
		t.Fatalf("another host's template keeps E0318: %v", err)
	}
}

// TestHostTemplateImports: a host whose code isn't Go declares the modules
// markup may call beside the template, and a call compiles as a script's does.
func TestHostTemplateImports(t *testing.T) {
	src := `<p>{money.format(Fee, "TZS")} {wf.label(State).upper()}</p>`
	b0, err := EmitHost([]HostTemplate{{Name: "pages/p.vuka.html", Src: []byte(src), Imports: map[string]string{"money": "app.money", "wf": "app.workflow"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := hostir.Marshal(b0.Pages["pages/p.vuka.html"], "")
	for _, want := range []string{
		`{"call":"app.money.format","args":[{"p":["Fee"]},{"lit":"TZS"}]}`,
		`{"call":"app.workflow.label","args":[{"p":["State"]}],"then":[{"method":"upper"}]}`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s\n%s", want, b)
		}
	}
}

func TestComputedMethodsCompileToSelfCalls(t *testing.T) {
	pages := []HostTemplate{{Name: "pages/counter.vuka.html", GoHost: true, Methods: []string{"Crumbs", "IsActive", "Total"},
		Src: []byte("<p>{Crumbs()}</p>\nif IsActive(\"/users\") {\n  <b>{Total().Cents}</b>\n}\n<ul>\nfor _, c := range crumbs {\n  <li>{IsActive(c.path)}</li>\n}\n</ul>\n")}}
	comps := []HostTemplate{{Name: "components/header.vuka.html", GoHost: true, Methods: []string{"Crumbs"}, Src: []byte("<nav>{Crumbs()}</nav>")}}
	b, err := EmitHost(pages, comps)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := hostir.Marshal(b.Pages["pages/counter.vuka.html"], "")
	for _, want := range []string{
		`{"call":"Crumbs","self":true,"args":[]}`,
		`{"call":"IsActive","self":true,"args":[{"lit":"/users"}]}`,
		`{"call":"Total","self":true,"args":[],"then":[{"field":"Cents"}]}`,
		`{"call":"IsActive","self":true,"args":[{"p":["c","path"]}]}`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("missing %s\n%s", want, page)
		}
	}
	comp, _ := hostir.MarshalComponent(b.Components[0], "")
	if !strings.Contains(string(comp), `{"call":"Crumbs","self":true,"on":"components.Header","args":[]}`) {
		t.Errorf("%s", comp)
	}
}

func TestComputedMethodsYieldToLoopsAndNeedAGoHost(t *testing.T) {
	src := "<ul>\nfor _, Crumbs := range crumbs {\n  <li>{Crumbs()}</li>\n}\n</ul>"
	_, err := EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", GoHost: true, Methods: []string{"Crumbs"}, Src: []byte(src)}}, nil)
	if err == nil || !strings.Contains(err.Error(), "this is a call") {
		t.Fatalf("a loop's item shadows the method: %v", err)
	}
	_, err = EmitHost([]HostTemplate{{Name: "pages/counter.vuka.html", Src: []byte("<p>{Crumbs()}</p>")}}, nil)
	if err == nil || !strings.Contains(err.Error(), "this is a call") {
		t.Fatalf("no methods, no calls: %v", err)
	}
}
