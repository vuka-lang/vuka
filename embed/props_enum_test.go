package vuka_test

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	"github.com/vuka-lang/vuka/embed/v2/internal/importstest"
)

func pillApp(t *testing.T, tag string) *vuka.App {
	t.Helper()
	app, err := vuka.New(vuka.Pages(fstest.MapFS{
		"counter.vuka.html":         {Data: []byte("<main>" + tag + "</main>")},
		"components/pill.vuka.html": {Data: []byte(`<i>{Tone}-{Accent}-{Size}</i>`)},
	}), vuka.Components(&importstest.Pill{}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&importstest.Counter{})
	t.Cleanup(func() { app.Close(context.Background()) })
	return app
}

func TestPropConstants(t *testing.T) {
	if err := pillApp(t, `<components.Pill tone="danger" accent="any css" size={3}/><components.Pill/>`).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ tag, want string }{
		{`<components.Pill tone="dnager"/>`, `"dnager" is no importstest.Tone`},
		{`<components.Pill tone="ToneDanger"/>`, `"ToneDanger" is no importstest.Tone`},
		{`<components.Pill size={2}/>`, `2 is no importstest.Size`},
	} {
		err := pillApp(t, c.tag).Check(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.tag, err, c.want)
		}
	}
}
