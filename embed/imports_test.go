package vuka_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vuka-lang/vuka/embed/v2"
	"github.com/vuka-lang/vuka/embed/v2/internal/importstest"
	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
)

const (
	moneyImport = "github.com/vuka-lang/vuka/embed/v2/internal/importstest/money"
)

// The registry the importstest package holds is what vuka generate imports
// writes for its imports; VUKA_UPDATE=1 rewrites it.
func TestImportsRegistryIsCurrent(t *testing.T) {
	set, err := embedimports.Load(".", "strings", "time", moneyImport)
	if err != nil || len(set.Errors) > 0 {
		t.Fatalf("%v %v", err, set.Errors)
	}
	src, err := embedimports.Generate(set, "importstest", []embedimports.Import{{Path: "strings"}, {Path: "time"}, {Path: moneyImport}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join("internal", "importstest", embedimports.FileName)
	if os.Getenv("VUKA_UPDATE") != "" {
		if err := os.WriteFile(file, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	have, _ := os.ReadFile(file)
	if !bytes.Equal(have, src) {
		t.Fatalf("%s is stale: VUKA_UPDATE=1 go test -run TestImportsRegistryIsCurrent", file)
	}
	for _, want := range []string{`"strings.ToUpper": p1.ToUpper`, `"` + moneyImport + `.Rate": vukaembed.Const(`, `"` + moneyImport + `.Currency": vukaembed.Var(&`, `"` + moneyImport + `.Days": vukaembed.Type[`, `"time.Duration": vukaembed.Type[`} {
		if !strings.Contains(strings.Join(strings.Fields(string(src)), " "), want) {
			t.Errorf("registry lacks %s", want)
		}
	}
}

const importsPage = `<script lang="go">
import (
	"strings"
	"time"

	"github.com/vuka-lang/vuka/embed/v2/internal/importstest/money"
)
</script>
<main>
  <h1>{strings.ToUpper(Title)}</h1>
  <p class="fee">{money.New(Fee).Format("TZS")}</p>
  <p class="cents">{money.New(Fee).Cents + 1}</p>
  <p class="rate">{money.Rate} {money.Currency}</p>
  <p class="double">{money.NewPtr(Fee).Double().Cents}</p>
  <p class="due">{money.Due(When, 3).Format("2006-01-02")}</p>
  <p class="parsed">{money.Parse("700")}</p>
  <p class="join">{strings.Join(Names, "+")}</p>
  <ul>
  for _, n := range Names {
    <li>{strings.ToUpper(n)}</li>
  }
  </ul>
  if strings.HasPrefix(Title, "pa") {
    <b>prefixed</b>
  }
  <i title={strings.Repeat("ab", 2)}>x</i>
  <span class="dur">{time.Duration(90).String()}</span>
</main>`

func importsApp(t *testing.T, markup string, opts ...vuka.Option) *vuka.App {
	t.Helper()
	app, err := vuka.New(append([]vuka.Option{vuka.Pages(fstest.MapFS{"counter.vuka.html": {Data: []byte(markup)}})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&importstest.Counter{})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	return app
}

func get(t *testing.T, app *vuka.App, path string) (int, string) {
	t.Helper()
	srv := httptest.NewServer(app.Page(&importstest.Counter{}, vuka.Route("/counter")))
	defer srv.Close()
	res, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestImportsRender(t *testing.T) {
	app := importsApp(t, importsPage)
	code, body := get(t, app, "/counter")
	if code != 200 {
		t.Fatalf("%d\n%s", code, body)
	}
	for _, want := range []string{
		`<h1>PAID</h1>`,
		`>TZS 123</p>`,
		`class="cents"`, `>12346</p>`,
		`>1.5 TZS</p>`,
		`>24690</p>`, // Double: a pointer method on a returned value
		`>2026-12-10</p>`,
		`&#34;Cents&#34;:700`,
		`>ada+grace</p>`,
		`<li>ADA</li>`, `<li>GRACE</li>`,
		`<b>prefixed</b>`,
		`title="abab"`,
		`>90ns</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
}

func TestImportsCheck(t *testing.T) {
	app := importsApp(t, importsPage)
	if err := app.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ expr, want string }{
		{`strings.ToUpper(Fee)`, "cannot use Fee (variable of type int64) as string value in argument to strings.ToUpper"},
		{`money.New(Title)`, "cannot use Title"},
		{`money.Chan()`, "a channel isn't data"},
		{`strings.NoSuch(Title)`, "undefined: strings.NoSuch"},
		{`money.New(Fee).Nope()`, "Nope undefined"},
	} {
		bad := importsApp(t, "<script lang=\"go\">\nimport (\n\t\"strings\"\n\t\"github.com/vuka-lang/vuka/embed/v2/internal/importstest/money\"\n)\n</script>\n<p>{"+c.expr+"}</p>")
		err := bad.Check(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v", c.expr, c.want, err)
		}
		if err != nil && !strings.Contains(err.Error(), "counter.vuka.html:7:") {
			t.Errorf("%s: no position: %v", c.expr, err)
		}
	}
}

func TestComputedMethodsAreTypeChecked(t *testing.T) {
	good := importsApp(t, "<script lang=\"go\">\nimport \"strings\"\n</script>\n<p>{Label(\"x-\")} {strings.ToUpper(Label(\"y\"))}</p>")
	if err := good.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ expr, want string }{
		{`Label(1)`, "cannot use 1 (untyped int constant) as string value in argument to Label"},
		{`Label()`, "not enough arguments in call to Label"},
		{`Feed()`, "a channel isn't data"},
		{`Label("a").Nope`, "Nope undefined"},
	} {
		bad := importsApp(t, "<script lang=\"go\">\nimport \"strings\"\n</script>\n<p>{"+c.expr+"}{strings.ToUpper(\"\")}</p>")
		err := bad.Check(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v", c.expr, c.want, err)
		}
	}
}

func TestComputedMethodsOfComponentsAreTypeChecked(t *testing.T) {
	page := func(call string) *vuka.App {
		app, err := vuka.New(vuka.Pages(fstest.MapFS{
			"counter.vuka.html":          {Data: []byte(`<components.Badge text="hi"/>`)},
			"components/badge.vuka.html": {Data: []byte("<b>{" + call + "}</b>")},
		}), vuka.Components(&importstest.Badge{}))
		if err != nil {
			t.Fatal(err)
		}
		app.Page(&importstest.Counter{})
		t.Cleanup(func() { app.Close(context.Background()) })
		return app
	}
	if err := page(`Shout("!")`).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := page(`Shout(1)`).Check(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cannot use 1 (untyped int constant) as string value in argument to Shout") {
		t.Fatalf("%v", err)
	}
}
