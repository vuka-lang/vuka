package vuka

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

type MoRepo struct {
	ID   int
	Name string
}

type MoPage struct {
	Component
	Repos []MoRepo
	sync  State[*MoRepo]
}

func (p *MoPage) RunSync(id int) error { return nil }

func moBody(t *testing.T, markup string) string {
	t.Helper()
	app, err := New(Pages(fstest.MapFS{"mopage.vuka.html": {Data: []byte(markup)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&MoPage{Repos: []MoRepo{{1, "a"}, {2, "b"}}}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux)
}

const moDoc = `<table>
  for _, r := range Repos {
    <tr onClick={sync = &MoRepo{ID: r.ID, Name: r.Name}}><td>{r.Name}</td></tr>
  }
</table>

<ui.ModalOf for={sync} let={t} title={ui.Text("Sync")}>
  <p>Sync {t.Name} now?</p>
  <input name="note" value={t.Name} />
  <slot:footer let={t}>
    <button onClick={RunSync(t.ID)}>Sync now</button>
  </slot:footer>
</ui.ModalOf>`

func normModalOf(s string) string {
	s = regexp.MustCompile(`c1:[a-z0-9]+:1`).ReplaceAllString(s, "c1:S:1")
	s = regexp.MustCompile(`vk-(c1-)?[a-z0-9]{8,}(-\d+)?`).ReplaceAllString(s, "vk-ID")
	s = regexp.MustCompile(`&#34;n&#34;:&#34;[^&]*&#34;,`).ReplaceAllString(s, "")
	return strings.ReplaceAll(s, "&#34;sy&#34;:1,", "")
}

// The closed modal is the markup ui's ModalOf renders, but for the ids,
// the state's key and what a host state is marked with (modalof.go.html is
// the Go page's, kept by cmd/vuka's TestModalOfGo).
func TestModalOfRendersAsGo(t *testing.T) {
	body := moBody(t, moDoc)
	i, j := strings.Index(body, "<vk-c "), strings.Index(body, "</vk-c>")
	if i < 0 || j < 0 {
		t.Fatalf("no page in\n%s", body)
	}
	want, err := os.ReadFile("../transpile/testdata/complang/modalof.go.html")
	if err != nil {
		t.Fatal(err)
	}
	if got := normModalOf(body[i : j+len("</vk-c>")]); got != normModalOf(strings.TrimSpace(string(want))) {
		t.Fatalf("got  %s\nwant %s", got, normModalOf(string(want)))
	}
}

type MoLive struct {
	Component
	Repos []MoRepo
	Last  string
	sync  State[*MoRepo]
}

func (p *MoLive) RunSync(id int) error {
	p.Last = "synced"
	return nil
}

var moFS = fstest.MapFS{"molive.vuka.html": {Data: []byte(`<main>
  <table>
    for _, r := range Repos {
      <tr class="row" onClick={sync = &MoRepo{ID: r.ID, Name: r.Name}}><td>{r.Name}</td></tr>
    }
  </table>
  <p class="last">{Last}</p>
</main>
<ui.ModalOf for={sync} let={t} title={ui.Text("Sync")}>
  <p class="body">Sync {t.Name} now?</p>
  <slot:footer let={t}>
    <button class="go" onClick={RunSync(t.ID)}>Sync {t.ID}</button>
  </slot:footer>
</ui.ModalOf>`)}}

// Opening the modal writes the state in the browser, and the content the
// server renders is for that value; closing writes nil and the modal hides.
func TestModalOfOpensWithTheValueAndCloses(t *testing.T) {
	srv := sigServer(t, moFS, &MoLive{Repos: []MoRepo{{1, "alpha"}, {2, "beta"}}}, "/molive")
	tb := sigTab(t, srv.URL+"/molive")
	tb.wait(`document.querySelector(".vk-modal-root").hidden`)
	tb.eval(`document.querySelectorAll(".row")[1].click()`)
	tb.wait(`!document.querySelector(".vk-modal-root").hidden && document.querySelector(".body") && document.querySelector(".body").textContent == "Sync beta now?"`)
	if got := tb.str(`document.querySelector(".go").textContent`); got != "Sync 2" {
		t.Fatalf("the footer: %q", got)
	}
	tb.eval(`document.querySelector(".go").click()`)
	tb.wait(`document.querySelector(".last").textContent == "synced"`)
	tb.eval(`document.querySelector(".vk-modal__close").click()`)
	tb.wait(`document.querySelector(".vk-modal-root").hidden`)
	tb.eval(`document.querySelectorAll(".row")[0].click()`)
	tb.wait(`document.querySelector(".body") && document.querySelector(".body").textContent == "Sync alpha now?"`)
}

type MoTitled struct {
	Component
	Name string
	sync State[*MoRepo]
}

func TestModalOfTitleAndIcon(t *testing.T) {
	cases := []struct{ name, tag, want string }{
		{"text", `title="A &amp; B"`, `<h2 class="vk-modal__title" id="`},
		{"a path", `title={ui.Text(Name)}`, `>Ada</h2>`},
		{"an expression", `title={ui.Text(Name + "!")}`, `>Ada!</h2>`},
		{"an icon", `icon={ui.Icon("plus")} title="T"`, `<span class="vk-modal__icon"><svg class="vk-icon"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			app, err := New(Pages(fstest.MapFS{"motitled.vuka.html": {Data: []byte(`<ui.ModalOf for={sync} let={t} ` + c.tag + `><p>x</p></ui.ModalOf>`)}}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { app.Close(t.Context()) })
			h := app.Page(&MoTitled{Name: "Ada"}, Route("/"))
			if err := app.Ready(t.Context()); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			mux.Handle("/{$}", h)
			if body := compBody(t, app, mux); !strings.Contains(body, c.want) {
				t.Fatalf("no %q in\n%s", c.want, body)
			}
		})
	}
	t.Run("markup", func(t *testing.T) {
		body := moBody2(t, `<ui.ModalOf for={sync} let={t}><slot:icon><i class="ic">*</i></slot:icon><slot:title>The <b>title</b></slot:title><p>x</p></ui.ModalOf>`)
		for _, want := range []string{`<span class="vk-modal__icon"><i class="ic">*</i></span>`, `>The <b>title</b></h2>`} {
			if !strings.Contains(body, want) {
				t.Fatalf("no %q in\n%s", want, body)
			}
		}
	})
}

func moBody2(t *testing.T, markup string) string {
	t.Helper()
	app, err := New(Pages(fstest.MapFS{"motitled.vuka.html": {Data: []byte(markup)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&MoTitled{Name: "Ada"}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux)
}

type MoPanel struct {
	Component
	Name string
	sync State[*MoRepo]
}

func (p *MoPanel) Pick() error { return nil }

type MoTwice struct{ Component }

// A modal in a component placed twice gets an id of each placement, as the
// AutoID of a Go tag is its place's: the ids of the two differ, and one
// placement's chains reload its own region.
func TestModalOfInAComponentPlacedTwice(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"motwice.vuka.html":             {Data: []byte(`<main><components.MoPanel name="a"/><components.MoPanel name="b"/></main>`)},
		"components/mo-panel.vuka.html": {Data: []byte(`<button onClick={Pick()}>{Name}</button><ui.ModalOf for={sync} let={t}><p>x</p></ui.ModalOf>`)},
	}), Components(&MoPanel{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&MoTwice{}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	ids := regexp.MustCompile(`<div id="(vk-[a-z0-9-]+)" class="vk-modal"`).FindAllStringSubmatch(body, -1)
	if len(ids) != 2 || ids[0][1] == ids[1][1] {
		t.Fatalf("the two placements' dialog ids: %v\n%s", ids, body)
	}
	for _, id := range ids {
		if strings.Count(body, "#"+id[1]+"&#34;") < 3 {
			t.Fatalf("the chains of %s reload another region:\n%s", id[1], body)
		}
	}
}
