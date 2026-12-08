package vukalaravel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	"go.laravel.com/auth"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

type ProfileForm struct {
	Name string `json:"name"`
}

func (f *ProfileForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required))
}

type Order struct {
	ID      int
	OwnerID int
}

// Settings has a plain form: no event, posting to a route of the app.
type Settings struct{ vuka.Component }

type Profile struct {
	vuka.Component
	Name   string
	Saved  string
	Orders []Order
}

func (p *Profile) Mount(ctx context.Context) error {
	p.Orders = []Order{{1, 7}, {2, 8}}
	return nil
}

func updateOrder(o *Order) auth.Ability[TUser] {
	return func(_ context.Context, u *TUser) error {
		return auth.Allow(u.ID == o.OwnerID)
	}
}

func (p *Profile) Fill(ctx context.Context) error { return nil }

func (p *Profile) Save(ctx context.Context, f ProfileForm) error {
	if err := Validate(ctx, &f); err != nil {
		return err
	}
	p.Saved = f.Name
	p.Flash("success", "profile saved")
	return nil
}

var errNoDelete = errors.New("may not delete")

func (p *Profile) Delete(ctx context.Context) error {
	return auth.Authorize(ctx, func(ctx context.Context, u *TUser) error { return errNoDelete })
}

func profileServer(t *testing.T) (*httptest.Server, *http.Client) {
	t.Helper()
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	client, _, _ := signedIn(t, srv)
	return srv, client
}

func fetch(t *testing.T, client *http.Client, url string) string {
	t.Helper()
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET %s: %d\n%s", url, res.StatusCode, b)
	}
	return string(b)
}

// Config.Shared feeds {shared}, an ability the user holds is a perm for
// ctx.can, and the framework's flash shows once in {messages}.
func TestSharedAbilitiesAndFlashOnAPage(t *testing.T) {
	srv, client := profileServer(t)
	page := fetch(t, client, srv.URL+"/profile")
	if !strings.Contains(page, "Portal of ada") || !strings.Contains(page, "can create") {
		t.Fatalf("shared or ctx.can:\n%s", page)
	}
	page = fetch(t, client, srv.URL+"/flash") // redirects to /profile
	if !strings.Contains(page, "info:welcome back") {
		t.Fatalf("the framework's flash isn't in {messages}:\n%s", page)
	}
}

// Validation failures come back as field errors, an event can authorize
// with the framework's gate, and its Flash reaches {messages}.
func TestEventsValidateAuthorizeAndFlash(t *testing.T) {
	srv, client := profileServer(t)
	page := fetch(t, client, srv.URL+"/profile")
	token, csrf := tokenOf(t, page), csrfOf(t, page)
	s := openEvents(t, client, srv.URL, token)
	post(t, client, srv.URL+"/_vuka/live?c="+s.id, csrf, "", map[string]any{"type": "join", "ref": 1, "v": 1})
	s.next(t)
	var name string
	ev := func(ref int, class string) string {
		m := map[string]any{"type": "event", "ref": ref, "event": "click"}
		if class == "save" {
			m["event"], m["target"], m["form"] = "submit", attrOf(t, page, `class="save"`, "data-vk-on-submit"), map[string][]string{"name": {name}}
		} else {
			m["target"] = attrOf(t, page, `class="`+class+`"`, "data-vk-on-click")
		}
		post(t, client, srv.URL+"/profile", csrf, s.id, m)
		return s.next(t)
	}
	if got := ev(2, "save"); !strings.Contains(got, "vk-summary") || !strings.Contains(strings.ToLower(got), "required") {
		t.Fatalf("a failed validation isn't field errors: %s", got)
	}
	name = "ada"
	if got := ev(4, "save"); !strings.Contains(got, "success:profile saved") || strings.Contains(strings.ToLower(got), "required") {
		t.Fatalf("a passing save: %s", got)
	}
	if got := ev(5, "del"); !strings.Contains(got, "may not delete") && !strings.Contains(got, "not allowed") && !strings.Contains(got, "forbidden") {
		t.Fatalf("auth.Authorize in an event: %s", got)
	}
}

// ContactForm is a vuka form checked by the framework's rules: its names
// are the json tags the rules' errors come back under.
type ContactForm struct {
	Email   string `json:"email" label:"Your email" input:"email"`
	Message string `json:"message" input:"textarea"`
}

func (f *ContactForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Message, rule.Required, rule.Max(20)),
	)
}

type Contact struct {
	vuka.Component
	Form vuka.Form[ContactForm]
	Sent string
}

// Send is only called once the framework's rules passed: the form's Rules
// are its Clean, so the handler checks nothing.
func (c *Contact) Send(ctx context.Context, f ContactForm) error {
	c.Sent = f.Email
	return nil
}

func init() {
	boardFS["contact.vuka.html"] = &fstest.MapFile{Data: []byte(`<main>
  <p class="sent">sent:{Sent}</p>
  <ui.Form for={Form} onSubmit={Send} submitLabel="Send"/>
</main>`)}
}

// A vuka.Form submits through the framework's validation: the rules'
// messages show at the fields the json tags name, and the visitor's input
// stays.
func TestFormValidatedByTheFramework(t *testing.T) {
	srv, client := profileServer(t)
	page := fetch(t, client, srv.URL+"/contact")
	for _, want := range []string{"Your email", `name="email"`, `type="email"`, `name="message"`, "<textarea"} {
		if !strings.Contains(page, want) {
			t.Fatalf("the form lacks %q:\n%s", want, page)
		}
	}
	token, csrf := tokenOf(t, page), csrfOf(t, page)
	s := openEvents(t, client, srv.URL, token)
	post(t, client, srv.URL+"/_vuka/live?c="+s.id, csrf, "", map[string]any{"type": "join", "ref": 1, "v": 1})
	s.next(t)
	submit := func(ref int, fields map[string][]string) string {
		post(t, client, srv.URL+"/contact", csrf, s.id, map[string]any{"type": "event", "ref": ref, "event": "submit", "target": attrOf(t, page, `data-vk-on-submit`, "data-vk-on-submit"), "form": fields})
		return s.next(t)
	}
	if got := submit(2, map[string][]string{"email": {"nope"}, "message": {"hi"}}); !strings.Contains(got, "valid email address") {
		t.Fatalf("the framework's email rule: %s", got)
	}
	if got := submit(3, map[string][]string{"email": {"ada@example.com"}, "message": {"this message is far too long"}}); !strings.Contains(got, "greater than 20") {
		t.Fatalf("the framework's max rule: %s", got)
	}
	if got := submit(5, map[string][]string{"email": {"ada@example.com"}, "message": {""}}); !strings.Contains(got, "The message field is required.") || strings.Contains(got, "Enter message") {
		t.Fatalf("the framework's required message, not the engine's: %s", got)
	}
	if got := submit(4, map[string][]string{"email": {"ada@example.com"}, "message": {"hello"}}); !strings.Contains(got, "sent:ada@example.com") {
		t.Fatalf("a passing submit: %s", got)
	}
}
