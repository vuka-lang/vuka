package vuka

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

type ChipHome struct {
	Component
	Tasks  []TfTask
	Orders []TfOrder
	Title  string
	Names  []string
	Groups [][]TfTask
}

func (c *ChipHome) Pending() []TfOrder { return nil }

func (c *ChipHome) Pick(id int) error { return nil }
func (c *ChipHome) Drop() error       { return nil }

type Chip struct {
	Component
	Label   string
	OnClick Action
	OnKey   Action
}

type ChipRow struct {
	Component
	Label  string
	Action Action
}

func chipBody(t *testing.T, fsys fstest.MapFS) string {
	t.Helper()
	app, err := New(Pages(fsys), Components(&Chip{}, &ChipRow{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&ChipHome{Title: "T"}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux)
}

func TestActionPropForwardedToAnElement(t *testing.T) {
	body := chipBody(t, fstest.MapFS{
		"chiphome.vuka.html":            {Data: []byte(`<main><components.Chip label="Pick" onClick={Pick(3)}/><components.Chip label="Key" onKey={Drop}/><components.Chip label="None"/></main>`)},
		"components/chip.vuka.html":     {Data: []byte(`<button onClick={OnClick} onKeyDown={OnKey}>{Label}</button>`)},
		"components/chip-row.vuka.html": {Data: []byte(`<i onClick={Action}>{Label}</i>`)},
	})
	for _, want := range []string{
		`<button data-vk-on-click="c1:Pick:3"><b>`[:0] + `data-vk-on-click="c1:Pick:3"`,
		`data-vk-on-keydown="c1:Drop"`,
		`>None</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("no %q:\n%s", want, body)
		}
	}
	if strings.Count(body, "data-vk-on-") != 2 {
		t.Fatalf("a prop the tag left out writes nothing:\n%s", body)
	}
}

func TestActionPropByAnyName(t *testing.T) {
	body := chipBody(t, fstest.MapFS{
		"chiphome.vuka.html":            {Data: []byte(`<main><components.ChipRow label="x" action={Drop}/></main>`)},
		"components/chip.vuka.html":     {Data: []byte(`<b>{Label}</b>`)},
		"components/chip-row.vuka.html": {Data: []byte(`<i onClick={Action}>{Label}</i>`)},
	})
	if !strings.Contains(body, `<i data-vk-on-click="c1:Drop">x</i>`) {
		t.Fatalf("an action prop set under its own name:\n%s", body)
	}
}

type ChipWrap struct {
	Component
	Label   string
	OnClick Action
}

type LiveChip struct {
	Component
	Label   string
	n       int
	OnClick Action
}

func (c *LiveChip) Bump() error { c.n++; return nil }

func TestActionPropForwardedThroughAComponent(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"chiphome.vuka.html":             {Data: []byte(`<main><p ref="panel">p</p><components.ChipWrap label="W" onClick={Pick(7)}/><components.ChipWrap label="J" onClick={ui.JS.Toggle(ui.Ref("panel"))}/></main>`)},
		"components/chip.vuka.html":      {Data: []byte(`<button onClick={OnClick}>{Label}</button>`)},
		"components/chip-wrap.vuka.html": {Data: []byte(`<components.Chip label={Label} onClick={OnClick}/>`)},
	}), Components(&Chip{}, &ChipWrap{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&ChipHome{Title: "T"}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	for _, want := range []string{`data-vk-on-click="c1:Pick:7"`, `data-vk-js-click=`} {
		if !strings.Contains(body, want) {
			t.Fatalf("no %q:\n%s", want, body)
		}
	}
}

func TestActionPropOnALiveComponent(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"chiphome.vuka.html":             {Data: []byte(`<main><components.LiveChip label="a" onClick={Pick(5)}/><components.LiveChip label="b"/></main>`)},
		"components/live-chip.vuka.html": {Data: []byte(`<button onClick={OnClick}>{Label}{n}</button>`)},
	}), Components(&LiveChip{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&ChipHome{Title: "T"}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	if !strings.Contains(body, `data-vk-on-click="c1:Pick:5">a0`) || strings.Count(body, "data-vk-on-click") != 1 {
		t.Fatalf("a live component forwards the caller's action, and writes nothing without one:\n%s", body)
	}
}

func TestTypeArgumentsOnATagAreDropped(t *testing.T) {
	body := chipBody(t, fstest.MapFS{
		"chiphome.vuka.html":            {Data: []byte(`<main><components.Chip[int] label="a"/><components.Chip[string] label="b"></components.Chip[string]></main>`)},
		"components/chip.vuka.html":     {Data: []byte(`<i>{Label}</i>`)},
		"components/chip-row.vuka.html": {Data: []byte(`<b>{Label}</b>`)},
	})
	if !strings.Contains(body, "<i>a</i><i>b</i>") {
		t.Fatalf("type arguments change nothing in the JSON world:\n%s", body)
	}
}

type AnyChip struct {
	Component
	Label string
	On    any
}

func TestAnyPropHoldsAnEventForwardedWithUIOn(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"chiphome.vuka.html":            {Data: []byte(`<main><components.AnyChip label="E" on={Pick(3)}/><components.AnyChip label="V" on={Title}/><components.AnyChip label="N"/></main>`)},
		"components/any-chip.vuka.html": {Data: []byte(`<button onClick={ui.On(On)}>{Label}</button>`)},
	}), Components(&AnyChip{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&ChipHome{Title: "T"}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	if !strings.Contains(body, `data-vk-on-click="c1:Pick:3"`) {
		t.Fatalf("an event given to an any prop:\n%s", body)
	}
	if strings.Count(body, "data-vk-on-") != 1 {
		t.Fatalf("a value given to an any prop is no handler, and a prop left out writes nothing:\n%s", body)
	}
}
