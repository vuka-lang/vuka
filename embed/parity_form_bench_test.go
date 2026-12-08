package vuka

import (
	"context"
	"regexp"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/host"
)

// The forms' side of the parity harness: the same form as a full vuka
// page's ui.FormFor and as an embedded vuka.Form, a visitor's events driven
// through live.Session.HandleJSON.
//
//	go test -run '^$' -bench ParityForm -count 10 ./embed | benchstat -
//
// A live check (the visitor leaving a wrong field), a submit refused by the
// rules, and a submit the handler takes; compare each row's ratio.

type benchAccount struct {
	Name  string `validate:"required,max=80"`
	Email string `validate:"required,email"`
	Plan  string `input:"radio" validate:"required"`
	Agree bool   `validate:"required"`
}

func (a *benchAccount) PlanChoices() []ui.Option {
	return []ui.Option{{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro"}}
}

// the embedded side's form, its choices asked as a Go method of it is.
type benchEmbedAccount struct {
	Name  string `validate:"required,max=80"`
	Email string `validate:"required,email"`
	Plan  string `input:"radio" validate:"required"`
	Agree bool   `validate:"required"`
}

func (a *benchEmbedAccount) PlanChoices(ctx context.Context) ([]Choice, error) {
	return []Choice{{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro"}}, nil
}

type fullJoin struct {
	ui.Live
	Form  ui.FormFor[benchAccount]
	Count int
}

func (p *fullJoin) Save(_ context.Context, a benchAccount) error {
	p.Count++
	return nil
}

func (p *fullJoin) Render() ui.Node {
	return ui.HTML(`<main>{form}<p>{p.Count}</p></main>`, ui.Form{For: ui.For(&p.Form), OnSubmit: p.Save, SubmitLabel: "Join"}, p.Count)
}

type ParityJoin struct {
	Component
	Form  Form[benchEmbedAccount]
	Count int
}

func (p *ParityJoin) Save(ctx context.Context, a benchEmbedAccount) error {
	p.Count++
	return nil
}

var parityFormFS = fstest.MapFS{"parityjoin.vuka.html": {Data: []byte(`<main><ui.Form for={Form} onSubmit={Save} submitLabel="Join"/><p>{Count}</p></main>`)}}

var formTargets = regexp.MustCompile(`data-vk-on-(submit|focusout)=\\"([^"\\]+)\\"`)

// formSession joins a page and finds the form's handlers in its render.
func formSession(tb testing.TB, s *live.Session) (submit, focusout string) {
	tb.Helper()
	out := s.HandleJSON(joinMsg(2))
	for _, m := range formTargets.FindAllSubmatch(out, -1) {
		switch string(m[1]) {
		case "submit":
			submit = string(m[2])
		case "focusout":
			focusout = string(m[2])
		}
	}
	if submit == "" || focusout == "" {
		tb.Fatalf("no form handlers in the join: %s", out)
	}
	return submit, focusout
}

type formSide struct {
	name   string
	join   func(tb testing.TB) *live.Session
	fields func(name, email, plan string, agree bool) string // the form's values as the browser sends them
}

func formSides(tb testing.TB) []formSide {
	app, err := New(Pages(parityFormFS))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&ParityJoin{}, Route("/join"))
	b, err := app.ready(context.Background())
	if err != nil {
		tb.Fatal(err)
	}
	m, err := host.DecodeManifest(b.manifest)
	if err != nil {
		tb.Fatal(err)
	}
	ha, err := host.NewApp(m, b.br)
	if err != nil {
		tb.Fatal(err)
	}
	vals := func(keys [4]string) func(name, email, plan string, agree bool) string {
		return func(name, email, plan string, agree bool) string {
			s := `{"` + keys[0] + `":["` + name + `"],"` + keys[1] + `":["` + email + `"],"` + keys[2] + `":["` + plan + `"]`
			if agree {
				s += `,"` + keys[3] + `":["true"]`
			}
			return s + `}`
		}
	}
	return []formSide{
		{"full", func(tb testing.TB) *live.Session {
			return live.NewSession(context.Background(), func(context.Context) ui.Node {
				return &ui.ComponentNode{Site: "join", Props: &fullJoin{}, Routed: true}
			})
		}, vals([4]string{"name", "email", "plan", "agree"})},
		{"embed", func(tb testing.TB) *live.Session {
			s, err := ha.NewSession(context.Background(), "/join")
			if err != nil {
				tb.Fatal(err)
			}
			return s
		}, vals([4]string{"Name", "Email", "Plan", "Agree"})},
	}
}

func benchFormEvent(b *testing.B, side formSide, typ string, values func() string, check string) {
	noVerify(b)
	s := side.join(b)
	b.Cleanup(s.Close)
	submit, focusout := formSession(b, s)
	target := submit
	if typ == "focusout" {
		target = focusout
	}
	msg := []byte(`{"type":"event","target":"` + target + `","event":"` + typ + `","form":` + values() + `}`)
	bytes := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out := s.HandleJSON(msg)
		if len(out) > 16 && string(out[:16]) == `{"type":"error",` {
			b.Fatalf("%s: %s", typ, out)
		}
		bytes += len(out)
	}
	b.ReportMetric(float64(bytes)/float64(b.N), "B/patch")
}

// The visitor leaves the email field with a wrong address in it: the form
// checks it and shows the error, the host not called.
func BenchmarkParityFormChange(b *testing.B) {
	for _, side := range formSides(b) {
		b.Run(side.name, func(b *testing.B) {
			benchFormEvent(b, side, "focusout", func() string { return side.fields("Ann", "bad", "free", true) }, "")
		})
	}
}

// A submit the rules refuse: every error and the summary, the handler not
// called.
func BenchmarkParityFormInvalidSubmit(b *testing.B) {
	for _, side := range formSides(b) {
		b.Run(side.name, func(b *testing.B) {
			benchFormEvent(b, side, "submit", func() string { return side.fields("", "bad", "", false) }, "")
		})
	}
}

// A submit every rule passes: the handler runs, the form empties.
func BenchmarkParityFormSubmit(b *testing.B) {
	for _, side := range formSides(b) {
		b.Run(side.name, func(b *testing.B) {
			benchFormEvent(b, side, "submit", func() string { return side.fields("Ann", "ann@example.com", "pro", true) }, "")
		})
	}
}

// The first live render of the form, and the heap its session holds.
func BenchmarkParityFormJoin(b *testing.B) {
	for _, side := range formSides(b) {
		b.Run(side.name, func(b *testing.B) {
			noVerify(b)
			bytes := 0
			b.ReportAllocs()
			for b.Loop() {
				s := side.join(b)
				bytes = len(s.HandleJSON(joinMsg(2)))
				s.Close()
			}
			b.ReportMetric(float64(bytes), "B/join")
		})
	}
}

// An embedded form patches what a full vuka one does, within the bar:
// the diff is the engine's own, the ids' lengths and the kit node's
// nesting the rest.
func TestParityFormPatchBytes(t *testing.T) {
	noVerify(t)
	sides := formSides(t)
	for _, c := range []struct{ name, typ, name_, email, plan string }{
		{"a wrong email", "focusout", "Ann", "bad", "free"},
		{"an invalid submit", "submit", "", "bad", ""},
		{"a passing submit", "submit", "Ann", "ann@example.com", "pro"},
	} {
		var sizes []int
		for _, side := range sides {
			s := side.join(t)
			submit, focusout := formSession(t, s)
			target := submit
			if c.typ == "focusout" {
				target = focusout
			}
			out := s.HandleJSON([]byte(`{"type":"event","target":"` + target + `","event":"` + c.typ + `","form":` + side.fields(c.name_, c.email, c.plan, c.typ == "submit" && c.plan != "") + `}`))
			sizes = append(sizes, len(out))
			s.Close()
		}
		if f, e := float64(sizes[0]), float64(sizes[1]); e > f*1.10 || e < f*0.90 {
			t.Errorf("%s: a full vuka event patches %d bytes, an embedded one %d: beyond the 10%% bar", c.name, sizes[0], sizes[1])
		}
	}
}
