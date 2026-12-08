package vuka

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/vuka-lang/ui/v2/live/host"
)

type JoinForm struct {
	Name     string  `label:"Full name" validate:"required,max=80"`
	Email    string  `validate:"required,email" help:"We'll send a link"`
	Plan     string  `input:"radio" validate:"required"`
	Nickname *string `help:"What we call you"`
	Agree    bool    `label:"I accept the terms" validate:"required" msg:"required=Accept the terms to continue"`
}

func (f *JoinForm) PlanChoices(ctx context.Context) ([]Choice, error) {
	return []Choice{{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro"}}, nil
}

func (f *JoinForm) Init(ctx context.Context) error {
	f.Plan = "free"
	return nil
}

type Join struct {
	Page
	Signup Form[JoinForm]
	Saved  string
}

func (j *Join) Save(ctx context.Context, f JoinForm) error {
	if f.Email == "taken@example.com" {
		return Invalid{}.Field("Email", "That address is registered")
	}
	j.Saved = f.Name + "/" + f.Plan
	j.PushNavigate("/welcome")
	return nil
}

var joinFS = fstest.MapFS{
	"join.vuka.html": {Data: []byte(`<main>
  <p class="saved">{Saved}</p>
  <ui.Form for={Signup} onSubmit={Save} submitLabel="Create account"/>
</main>`)},
}

// formPage serves pages over an app and returns a client holding its cookies.
func formPage(t *testing.T, fs fstest.MapFS, path string, page any, opts ...Option) (*httptest.Server, *http.Client) {
	t.Helper()
	app, err := New(append([]Option{Pages(fs)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	mux := http.NewServeMux()
	mux.Handle(path, app.Page(page))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return srv, &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func get(t *testing.T, c *http.Client, u string) string {
	t.Helper()
	res, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("GET %s: %d\n%s", u, res.StatusCode, b)
	}
	return string(b)
}

var hiddenRE = regexp.MustCompile(`<input type="hidden" name="(_vk_[A-Za-z_.]+)" value="([^"]*)">`)

// postForm posts what a browser without script would: the page's hidden
// fields (the form's id, idempotency key, csrf token) and the values.
func postForm(t *testing.T, c *http.Client, u, page string, vals url.Values) (int, string, string) {
	t.Helper()
	body := url.Values{}
	for _, m := range hiddenRE.FindAllStringSubmatch(page, -1) {
		body.Set(m[1], html.UnescapeString(m[2]))
	}
	for k, v := range vals {
		body[k] = v
	}
	res, err := c.PostForm(u, body)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Location"), string(b)
}

func TestFormRendersFromTheStruct(t *testing.T) {
	srv, c := formPage(t, joinFS, "/join", &Join{})
	page := get(t, c, srv.URL+"/join")
	for _, want := range []string{
		`<label class="vk-field__label" for="join-form-name">Full name</label>`,
		`type="email"`,
		"We&#39;ll send a link",
		`type="radio" checked`, // Init chose free; the choices came from PlanChoices
		`>Pro</label>`,
		"(optional)", // the pointer field
		`aria-required="true"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %q:\n%s", want, page)
		}
	}
}

func TestFormSubmitChecksThenRunsTheHandler(t *testing.T) {
	srv, c := formPage(t, joinFS, "/join", &Join{})
	page := get(t, c, srv.URL+"/join")

	status, _, body := postForm(t, c, srv.URL+"/join", page, url.Values{"Email": {"bad"}, "Plan": {"pro"}})
	if status != 422 {
		t.Fatalf("a failing form posted: %d\n%s", status, body)
	}
	for _, want := range []string{"Enter an email address in the correct format", "Enter full name", "Accept the terms to continue", "There is a problem"} {
		if !strings.Contains(body, want) {
			t.Errorf("the refused form doesn't show %q:\n%s", want, body)
		}
	}

	status, _, body = postForm(t, c, srv.URL+"/join", page, url.Values{"Name": {"Ann"}, "Email": {"taken@example.com"}, "Plan": {"pro"}, "Agree": {"true"}})
	if status != 422 || !strings.Contains(body, "That address is registered") {
		t.Fatalf("a handler's field error: %d\n%s", status, body)
	}

	status, loc, body := postForm(t, c, srv.URL+"/join", page, url.Values{"Name": {"Ann"}, "Email": {"ann@example.com"}, "Plan": {"pro"}, "Agree": {"true"}})
	if status != 303 || loc != "/welcome" {
		t.Fatalf("a passing form: %d to %q\n%s", status, loc, body)
	}
}

// Edit is a page editing a record: the form loads it, the handler resets.
type Record struct {
	Name  string
	Email string
	Age   *int
	Admin bool // the form doesn't declare it
}

type EditForm struct {
	Name  string `validate:"required"`
	Email string `validate:"required,email"`
	Age   *int   `validate:"min=18"`
}

type Edit struct {
	Page
	Form   Form[EditForm]
	Record Record `vuka:"-"`
}

func (p *Edit) Mount(ctx context.Context) error {
	p.Form.LoadFrom(Record{Name: "Ann", Email: "ann@example.com", Age: ptr(30), Admin: true})
	return nil
}

func (p *Edit) Discard(ctx context.Context) error { p.Form.Reset(); return nil }

func (p *Edit) Rename(ctx context.Context, name string) error {
	v := p.Form.Values()
	v.Name = name
	p.Form.Load(v)
	return nil
}

func (p *Edit) Save(ctx context.Context, f EditForm) error {
	var rec Record
	rec.Admin = true
	if got := Apply(f, &rec); strings.Join(got, ",") != "Name,Email,Age" {
		return Invalid{}.Field("", "applied "+strings.Join(got, ","))
	}
	p.Flash("success", rec.Name+"/"+rec.Email+"/"+fmtPtr(rec.Age)+"/"+fmt.Sprint(rec.Admin))
	return nil
}

func ptr[T any](v T) *T { return &v }

func fmtPtr(p *int) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprint(*p)
}

var editFS = fstest.MapFS{"edit.vuka.html": {Data: []byte(`<main>
  <p class="dirty">{Form.dirty}</p>
  <ui.Form for={Form} onSubmit={Save}/>
  <button class="discard" onClick={Discard()}>discard</button>
</main>`)}}

func builtBridge(t *testing.T, fs fstest.MapFS, pages ...any) *bridge {
	t.Helper()
	app, err := New(Pages(fs))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		app.Page(p)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	return app.built.Load().br
}

func valuesOf(t *testing.T, state map[string]any, form string) map[string]any {
	t.Helper()
	f, ok := state[form].(map[string]any)
	if !ok {
		t.Fatalf("no form %s in %v", form, state)
	}
	v, _ := f["values"].(map[string]any)
	return v
}

// LoadFrom copies a record's fields of the form's names and kinds; Load
// and Reset travel as ops beside the values.
func TestFormLoadResetAndRecords(t *testing.T) {
	b := builtBridge(t, editFS, &Edit{})
	ctx := context.Background()
	m, err := b.Mount(ctx, host.MountRequest{Component: "embed.Edit", Session: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	vals := valuesOf(t, m.State, "Form")
	if vals["Name"] != "Ann" || vals["Email"] != "ann@example.com" || vals["Age"] != float64(30) {
		t.Fatalf("LoadFrom: %v", vals)
	}
	if _, ok := vals["Admin"]; ok {
		t.Fatalf("the form carries a field it doesn't declare: %v", vals)
	}
	if op := m.State["Form"].(map[string]any)["op"]; op != "load" {
		t.Fatalf("a form loaded in Mount is loaded: op %v", op)
	}

	// an event that leaves the form alone sends its values back unchanged
	st := map[string]any{"Form": map[string]any{"values": vals, "dirty": true, "changed": []any{"Name"}, "touched": []any{}, "errors": map[string]any{}, "valid": true}}
	r, err := b.Event(ctx, host.EventRequest{Component: "embed.Edit", Session: "s1", Event: "Rename", Args: []any{"Bea"}, State: st})
	if err != nil {
		t.Fatal(err)
	}
	f := r.State["Form"].(map[string]any)
	if valuesOf(t, r.State, "Form")["Name"] != "Bea" || f["op"] != "load" {
		t.Fatalf("Load in an event: %v", f)
	}
	r, err = b.Event(ctx, host.EventRequest{Component: "embed.Edit", Session: "s1", Event: "Discard", State: st})
	if err != nil {
		t.Fatal(err)
	}
	f = r.State["Form"].(map[string]any)
	if _, ok := f["values"]; ok || f["op"] != "reset" {
		t.Fatalf("Reset sends the op and no values: %v", f)
	}
	r, err = b.Event(ctx, host.EventRequest{Component: "embed.Edit", Session: "s1", Event: "Save", Args: []any{map[string]any{"Name": "Bea", "Email": "bea@example.com", "Age": nil}}, State: st})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Flash) != 1 || r.Flash[0].Text != "Bea/bea@example.com/nil/true" {
		t.Fatalf("Apply: %+v", r.Flash)
	}
}

type CityForm struct {
	Country string `validate:"required"`
	City    string `validate:"required" depends:"Country"`
}

func (f *CityForm) CountryChoices(ctx context.Context) ([]Choice, error) {
	return []Choice{{Value: "tz", Label: "Tanzania"}, {Value: "ke", Label: "Kenya"}}, nil
}

type Geo struct{}

func (f *CityForm) CityChoices(ctx context.Context, g *Geo) ([]Choice, error) {
	if f.Country == "tz" {
		return []Choice{{Value: "dar", Label: "Dar es Salaam", Group: "Coast"}}, nil
	}
	return nil, nil
}

type Place struct {
	Page
	Where Form[CityForm]
}

var placeFS = fstest.MapFS{"place.vuka.html": {Data: []byte(`<ui.Form for={Where}/>`)}}

// A field's choices follow the form's values: the receiver is a form
// holding what the engine sent, and the method's dependencies are injected.
func TestFormChoicesFollowTheValues(t *testing.T) {
	app, err := New(Pages(placeFS), Provide(&Geo{}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Place{})
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	b := app.built.Load().br
	res, err := b.Choices(context.Background(), host.ChoicesRequest{Component: "embed.Place", Form: "Where", Field: "City", Values: map[string]any{"Country": "tz"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Choices) != 1 || res.Choices[0].Value != "dar" || res.Choices[0].Group != "Coast" {
		t.Fatalf("choices for tz: %+v", res.Choices)
	}
	res, _ = b.Choices(context.Background(), host.ChoicesRequest{Component: "embed.Place", Form: "Where", Field: "City", Values: map[string]any{"Country": "ke"}})
	if len(res.Choices) != 0 {
		t.Fatalf("choices for ke: %+v", res.Choices)
	}
	if _, err := b.Choices(context.Background(), host.ChoicesRequest{Component: "embed.Place", Form: "Where", Field: "Nope"}); err == nil {
		t.Fatal("choices of a field with none")
	}
}

func TestFormMsgTag(t *testing.T) {
	for in, want := range map[string]map[string]string{
		"required=Enter your name":                               {"required": "Enter your name"},
		`required=Enter your name, as on your ID,max=Shorten it`: {"required": "Enter your name, as on your ID", "max": "Shorten it"},
		`required=A\, B,max=C\\D`:                                {"required": "A, B", "max": `C\D`},
		"email=Use a work address, please":                       {"email": "Use a work address, please"},
	} {
		got := parseMsg(in)
		if len(got) != len(want) {
			t.Errorf("%q: %v, want %v", in, got, want)
			continue
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%q: %s = %q, want %q", in, k, got[k], v)
			}
		}
	}
}

func TestFormFieldNamedByPointer(t *testing.T) {
	var f Form[JoinForm]
	if got := f.Name(&f.V.Email); got != "Email" {
		t.Fatalf("Name(&V.Email) = %q", got)
	}
	if got := f.Name("Plan"); got != "Plan" {
		t.Fatalf("Name(string) = %q", got)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a pointer to no field named a field")
		}
	}()
	var other string
	f.Name(&other)
}

type BadForm struct {
	When map[string]string
}

type BadPage struct {
	Page
	Form Form[BadForm]
}

type NamedTwice struct {
	A string `form:"x"`
	B string `json:"x"`
}

type TwicePage struct {
	Page
	Form Form[NamedTwice]
}

type StrayChoices struct {
	Name string
}

func (f *StrayChoices) NmeChoices(ctx context.Context) ([]Choice, error) { return nil, nil }

type StrayPage struct {
	Page
	Form Form[StrayChoices]
}

func TestFormDeclarationErrors(t *testing.T) {
	for _, tc := range []struct {
		page any
		want string
	}{
		{&BadPage{}, "a map[string]string field isn't one a form takes"},
		{&TwicePage{}, "are one name to a form"},
		{&StrayPage{}, "gives the choices of a field StrayChoices hasn't"},
	} {
		app, err := New(Pages(fstest.MapFS{strings.ToLower(reflect.TypeOf(tc.page).Elem().Name()) + ".vuka.html": {Data: []byte(`<main/>`)}}))
		if err != nil {
			t.Fatal(err)
		}
		app.Page(tc.page)
		err = app.Ready(context.Background())
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%T: %v, want %q", tc.page, err, tc.want)
		}
	}
}

func TestFormsConfigIsTheManifests(t *testing.T) {
	app, err := New(Pages(joinFS), Forms(FormsConfig{MarkRequired: true, Messages: map[string]map[string]string{"sw": {"validate.required": "Weka {label}"}}}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Join{})
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	var m struct {
		Forms struct {
			MarkRequired bool                         `json:"mark_required"`
			Messages     map[string]map[string]string `json:"messages"`
		} `json:"forms"`
	}
	json.Unmarshal(app.built.Load().manifest, &m)
	if !m.Forms.MarkRequired || m.Forms.Messages["sw"]["validate.required"] != "Weka {label}" {
		t.Fatalf("manifest forms: %+v", m.Forms)
	}
	if _, err := New(Forms(FormsConfig{Messages: map[string]map[string]string{"": {"a": "b"}}})); err == nil {
		t.Fatal("a catalogue without a language")
	}
}

// Over the socket the visitor's typing is checked as it goes and a submit
// runs the handler once every rule passes.
func TestFormLive(t *testing.T) {
	srv, c := formPage(t, joinFS, "/join", &Join{})
	page := get(t, c, srv.URL+"/join")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, page), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["type"] == "error" {
		t.Fatalf("join: %v", m)
	}
	target := attrOf(t, page, `data-vk-on-submit`, "data-vk-on-submit")
	submit := func(ref int, vals map[string][]string) string {
		send(t, ctx, ws, map[string]any{"type": "event", "ref": ref, "event": "submit", "target": target, "form": vals})
		var out strings.Builder
		for i := 0; i < 4; i++ {
			b, _ := json.Marshal(read(t, ctx, ws))
			out.Write(b)
			if strings.Contains(out.String(), `"ref":`+fmt.Sprint(ref)) {
				break
			}
		}
		return out.String()
	}
	got := submit(2, map[string][]string{"Name": {""}, "Email": {"bad"}, "Plan": {"pro"}})
	if !strings.Contains(got, "Enter full name") || !strings.Contains(got, "Enter an email address in the correct format") {
		t.Fatalf("a failing submit over the socket: %s", got)
	}
	got = submit(3, map[string][]string{"Name": {"Ann"}, "Email": {"ann@example.com"}, "Plan": {"pro"}, "Agree": {"true"}})
	if !strings.Contains(got, "Ann/pro") || !strings.Contains(got, "/welcome") {
		t.Fatalf("a passing submit over the socket: %s", got)
	}
}

type Accounts struct{ taken map[string]bool }

type RegisterForm struct {
	Email    string `validate:"required,email"`
	Password string `input:"password" validate:"required,min=8"`
}

// CleanEmail checks what the rules can't: an address already registered.
// A lookup waits for the submit.
func (f *RegisterForm) CleanEmail(ctx context.Context, users *Accounts) error {
	if FormLive(ctx) {
		return nil
	}
	if users.taken[f.Email] {
		return Errorf("That email address is already registered")
	}
	return nil
}

// Clean checks the form as a whole, after every field.
func (f *RegisterForm) Clean(ctx context.Context) error {
	switch {
	case f.Password == f.Email:
		return Invalid{}.Field("Password", "Choose a password that isn't your email")
	case f.Password == "password1":
		return Errorf("That password is too common")
	}
	return nil
}

type Register struct {
	Page
	Form  Form[RegisterForm]
	Count int
}

func (r *Register) Save(ctx context.Context, f RegisterForm) error {
	r.Count++
	return nil
}

var registerFS = fstest.MapFS{"register.vuka.html": {Data: []byte(`<main><p class="count">{Count}</p><ui.Form for={Form} onSubmit={Save}/></main>`)}}

func registerServer(t *testing.T, opts ...Option) (*httptest.Server, *http.Client) {
	return formPage(t, registerFS, "/register", &Register{}, append([]Option{Provide(&Accounts{taken: map[string]bool{"taken@example.com": true}})}, opts...)...)
}

// Clean<Field> and Clean are the form's checks after its rules, with their
// dependencies injected; their errors land at their fields and the summary.
func TestFormCleanMethods(t *testing.T) {
	srv, c := registerServer(t)
	page := get(t, c, srv.URL+"/register")
	post := func(email, pw string) (int, string, string) {
		return postForm(t, c, srv.URL+"/register", page, url.Values{"Email": {email}, "Password": {pw}})
	}
	if status, _, body := post("taken@example.com", "longenough"); status != 422 || !strings.Contains(body, "That email address is already registered") {
		t.Fatalf("Clean<Field>: %d\n%s", status, body)
	}
	if status, _, body := post("ann@example.com", "ann@example.com"); status != 422 || !strings.Contains(body, "Choose a password that isn&#39;t your email") {
		t.Fatalf("Clean at a field: %d\n%s", status, body)
	}
	status, _, body := post("ann@example.com", "password1")
	if status != 422 || !strings.Contains(body, "That password is too common") || !strings.Contains(body, "There is a problem") {
		t.Fatalf("Clean in the summary: %d\n%s", status, body)
	}
	// a field failing its rules is never asked: the rule's message shows
	if status, _, body := post("bad", "longenough"); status != 422 || !strings.Contains(body, "Enter an email address in the correct format") || strings.Contains(body, "already registered") {
		t.Fatalf("rules first: %d\n%s", status, body)
	}
	if status, _, body := post("ann@example.com", "longenough"); status != 200 && status != 303 {
		t.Fatalf("a passing form: %d\n%s", status, body)
	}
}

func TestFormCleanLiveFlag(t *testing.T) {
	app, err := New(Pages(registerFS), Provide(&Accounts{taken: map[string]bool{"taken@example.com": true}}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Register{})
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	b := app.built.Load().br
	req := host.CleanRequest{Component: "embed.Register", Form: "Form", Field: "Email", Values: map[string]any{"Email": "taken@example.com", "Password": "x"}}
	res, err := b.Clean(context.Background(), req)
	if err != nil || len(res.Errors[""]) != 1 {
		t.Fatalf("a submit's check: %+v %v", res, err)
	}
	req.Live = true
	if res, err = b.Clean(context.Background(), req); err != nil || len(res.Errors) != 0 {
		t.Fatalf("a live check passes: %+v %v", res, err)
	}
	if _, err := b.Clean(context.Background(), host.CleanRequest{Component: "embed.Register", Form: "Form", Field: "Password"}); err == nil {
		t.Fatal("a field without a Clean was asked")
	}
}

// failingForm's Clean returns an error that isn't a message for the
// visitor: the check fails to run.
type brokenForm struct{ Name string }

func (f *brokenForm) Clean(ctx context.Context) error {
	return fmt.Errorf("the lookup service is down")
}

type BrokenPage struct {
	Page
	Form Form[brokenForm]
}

func TestFormCleanFailureIsNoMessage(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"brokenpage.vuka.html": {Data: []byte(`<ui.Form for={Form}/>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&BrokenPage{})
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, err = app.built.Load().br.Clean(context.Background(), host.CleanRequest{Component: "embed.BrokenPage", Form: "Form", Values: map[string]any{"Name": "x"}})
	if err == nil || !strings.Contains(err.Error(), "the lookup service is down") {
		t.Fatalf("a failing Clean: %v", err)
	}
}

type frameworkChecker struct{ seen []string }

func (c *frameworkChecker) Handles(t reflect.Type) bool { return t == reflect.TypeFor[JoinForm]() }
func (c *frameworkChecker) Validate(ctx context.Context, form any) (Invalid, error) {
	f := form.(*JoinForm)
	c.seen = append(c.seen, f.Name)
	if f.Name == "Bob" {
		return Invalid{"Name": {"The name field is reserved."}, "": {"Fix the form."}}, nil
	}
	return nil, nil
}

// An app's validator checks the forms it handles as their Clean.
func TestFormValidationByTheFramework(t *testing.T) {
	ck := &frameworkChecker{}
	srv, c := formPage(t, joinFS, "/join", &Join{}, FormValidation(ck))
	page := get(t, c, srv.URL+"/join")
	status, _, body := postForm(t, c, srv.URL+"/join", page, url.Values{"Name": {"Bob"}, "Email": {"bob@example.com"}, "Plan": {"pro"}, "Agree": {"true"}})
	if status != 422 || !strings.Contains(body, "The name field is reserved.") || !strings.Contains(body, "Fix the form.") {
		t.Fatalf("the validator's errors: %d\n%s", status, body)
	}
	status, loc, _ := postForm(t, c, srv.URL+"/join", page, url.Values{"Name": {"Ann"}, "Email": {"ann@example.com"}, "Plan": {"pro"}, "Agree": {"true"}})
	if status != 303 || loc != "/welcome" || len(ck.seen) == 0 {
		t.Fatalf("a passing form: %d %q seen %v", status, loc, ck.seen)
	}
}

var ownFS = fstest.MapFS{"join.vuka.html": {Data: []byte(`<main>
  <p class="saved">{Saved}</p>
  <form for={Signup} onSubmit={Save} class="stack" autocomplete="off">
    <label for={Signup.Name}/>
    <ui.Error for={Signup.Name}/>
    <input model={Signup.Name} class="input" placeholder="Ann Lee"/>
    <label for={Signup.Email}>Your address</label>
    <input model.lazy={Signup.Email} class="input"/>
    <select model={Signup.Plan} class="select"/>
    <input type="checkbox" model={Signup.Agree}/>
    <ui.Summary/>
    <button class="go">Join</button>
  </form>
</main>`)}}

// A form lays itself out with <form for>, <label for> and <input model>:
// the engine writes what the form's tags write, and the page's own
// classes and attributes stay.
func TestFormOwnMarkup(t *testing.T) {
	srv, c := formPage(t, ownFS, "/join", &Join{})
	page := get(t, c, srv.URL+"/join")
	for _, want := range []string{
		`<form class="stack" method="post" id="join-form"`,
		`autocomplete="off"`,
		`<label for="join-form-name">Full name</label>`,
		`<label for="join-form-email">Your address</label>`,
		`name="Name" id="join-form-name"`,
		`placeholder="Ann Lee"`,
		`class="input"`,
		`<select name="Plan" id="join-form-plan"`,
		`<option value="pro">Pro</option>`,
		`type="checkbox"`,
		`<button class="go">Join</button>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, `class="vk-form"`) || strings.Contains(page, "vk-field__label") {
		t.Errorf("the page's own form carries the kit's:\n%s", page)
	}
	status, _, body := postForm(t, c, srv.URL+"/join", page, url.Values{"Email": {"bad"}, "Plan": {"pro"}})
	if status != 422 || !strings.Contains(body, "Enter full name") || !strings.Contains(body, "There is a problem") {
		t.Fatalf("a failing submit: %d\n%s", status, body)
	}
}

type BookingForm struct {
	Day    time.Time  `input:"date"`
	Starts *time.Time `input:"datetime-local"`
}

type Booking struct {
	Page
	Form  Form[BookingForm]
	Taken string
}

func (b *Booking) Book(ctx context.Context, f BookingForm) error {
	b.Taken = f.Day.Format("2006-01-02")
	if f.Starts != nil {
		b.Taken += " " + f.Starts.Format("15:04")
	}
	b.PushNavigate("/booked?" + b.Taken)
	return nil
}

func (b *Booking) Mount(ctx context.Context) error {
	b.Form.Load(BookingForm{Day: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)})
	return nil
}

var bookingFS = fstest.MapFS{"booking.vuka.html": {Data: []byte(`<ui.Form for={Form} onSubmit={Book}/>`)}}

// A date is a time.Time field: its control is a date's, empty is nil for a
// pointer, and the handler gets times.
func TestFormDates(t *testing.T) {
	srv, c := formPage(t, bookingFS, "/booking", &Booking{})
	page := get(t, c, srv.URL+"/booking")
	for _, want := range []string{`type="date"`, `value="2026-12-25"`, `type="datetime-local"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %q:\n%s", want, page)
		}
	}
	status, loc, body := postForm(t, c, srv.URL+"/booking", page, url.Values{"Day": {"2026-12-31"}, "Starts": {"2026-12-31T18:30"}})
	if status != 303 || loc != "/booked?2026-12-31 18:30" {
		t.Fatalf("a date submit: %d %q\n%s", status, loc, body)
	}
	page = get(t, c, srv.URL+"/booking")
	status, loc, body = postForm(t, c, srv.URL+"/booking", page, url.Values{"Day": {"2027-01-02"}, "Starts": {""}})
	if status != 303 || loc != "/booked?2027-01-02" {
		t.Fatalf("an empty optional date: %d %q\n%s", status, loc, body)
	}
	page = get(t, c, srv.URL+"/booking")
	if status, _, body = postForm(t, c, srv.URL+"/booking", page, url.Values{"Day": {"someday"}}); status != 422 {
		t.Fatalf("a bad date: %d\n%s", status, body)
	}
}

var groupedFS = fstest.MapFS{"join.vuka.html": {Data: []byte(`<main>
  <form for={Signup} onSubmit={Save}>
    <fieldset for={Signup.Plan} class="group">
      <legend/>
      <ui.Choices for={Signup.Plan}/>
    </fieldset>
  </form>
  <button form={Signup} class="out">Go</button>
</main>`)}}

// A choice field's fieldset carries its legend, and a button outside the
// form belongs to it by the form's id.
func TestFormFieldsetAndBoundControl(t *testing.T) {
	srv, c := formPage(t, groupedFS, "/join", &Join{})
	page := get(t, c, srv.URL+"/join")
	for _, want := range []string{`<fieldset data-vk-name="Plan" class="group"`, `<legend>Plan</legend>`, `<button form="join-form" class="out">Go</button>`, `class="vk-choices"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
}

type LineItem struct {
	Product  string `validate:"required"`
	Quantity int    `validate:"min=1"`
}

type BasketForm struct {
	Customer string
	Lines    []LineItem `min:"1" max:"3" label:"Basket lines"`
}

type Basket struct {
	Page
	Form  Form[BasketForm]
	Saved string
}

func (o *Basket) Mount(ctx context.Context) error {
	o.Form.V.Lines = []LineItem{{Product: "mug", Quantity: 2}}
	o.Form.Load(o.Form.V)
	return nil
}

func (o *Basket) Save(ctx context.Context, f BasketForm) error {
	var parts []string
	for _, l := range f.Lines {
		parts = append(parts, fmt.Sprintf("%sx%d", l.Product, l.Quantity))
	}
	o.Saved = strings.Join(parts, ";")
	o.PushNavigate("/ordered?" + o.Saved)
	return nil
}

var basketFS = fstest.MapFS{"basket.vuka.html": {Data: []byte(`<ui.Form for={Form} onSubmit={Save}>
  <ui.Field for={Form.Customer}/>
  <ui.FormRows for={Form.Lines} addLabel="Add line">
    <slot:row let={r}>
      <ui.Field for={r.Product}/>
      <ui.Field for={r.Quantity}/>
    </slot:row>
  </ui.FormRows>
</ui.Form>`)}}

// A formset is a slice of row structs: the rows bind, check and submit with
// the form, a row's error shows at its field, and the handler takes the rows.
func TestFormRows(t *testing.T) {
	srv, c := formPage(t, basketFS, "/basket", &Basket{})
	page := get(t, c, srv.URL+"/basket")
	for _, want := range []string{`name="Lines.r1.Product"`, `name="Lines.r1.Quantity"`, `value="mug"`, `value="2"`, "Add line", ">Remove<"} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %q:\n%s", want, page)
		}
	}
	status, _, body := postForm(t, c, srv.URL+"/basket", page, url.Values{"Customer": {"Ann"}, "Lines.r1.Product": {"mug"}, "Lines.r1.Quantity": {"0"}})
	if status != 422 || !strings.Contains(body, "There is a problem") {
		t.Fatalf("a bad row: %d\n%s", status, body)
	}
	page = get(t, c, srv.URL+"/basket")
	status, loc, body := postForm(t, c, srv.URL+"/basket", page, url.Values{"Customer": {"Ann"}, "Lines.r1.Product": {"cap"}, "Lines.r1.Quantity": {"3"}})
	if status != 303 || loc != "/ordered?capx3" {
		t.Fatalf("a good row: %d %q\n%s", status, loc, body)
	}
}

type Delivery struct {
	Street string `validate:"required"`
	City   string `validate:"required"`
}

type ShipForm struct {
	Name    string
	Address Delivery `label:"Delivery address"`
}

type Ship struct {
	Page
	Form Form[ShipForm]
}

func (s *Ship) Save(ctx context.Context, f ShipForm) error {
	s.PushNavigate("/shipped?" + f.Address.Street + "," + f.Address.City)
	return nil
}

var shipFS = fstest.MapFS{"ship.vuka.html": {Data: []byte(`<form for={Form} onSubmit={Save}>
  <ui.Field for={Form.Name}/>
  <fieldset for={Form.Address}>
    <legend/>
    <label for={Street}/>
    <input model={Street}/>
    <ui.Field for={City}/>
  </fieldset>
</form>`)}}

// A struct of fields is a group: its fields are the form's, named by the
// group and their own name, and a fieldset for it lays them out.
func TestFormGroup(t *testing.T) {
	srv, c := formPage(t, shipFS, "/ship", &Ship{})
	page := get(t, c, srv.URL+"/ship")
	for _, want := range []string{`<legend>Delivery address</legend>`, `name="Address_Street"`, `name="Address_City"`, `>Street</label>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %q:\n%s", want, page)
		}
	}
	status, loc, body := postForm(t, c, srv.URL+"/ship", page, url.Values{"Name": {"Ann"}, "Address_Street": {"Main St"}, "Address_City": {"Dar"}})
	if status != 303 || loc != "/shipped?Main St,Dar" {
		t.Fatalf("a group submit: %d %q\n%s", status, loc, body)
	}
}

type RenameForm struct {
	Name string `validate:"required,max=12"`
}

type Task struct {
	ID   int
	Name string
}

type Tasks struct {
	Page
	List Stream[Task] `key:"ID"`
	Last string
}

func (p *Tasks) Mount(ctx context.Context) error {
	p.List.Insert(Task{ID: 1, Name: "one"}, Task{ID: 2, Name: "two"})
	return nil
}

func (p *Tasks) Rename(ctx context.Context, id int, f RenameForm) error {
	if f.Name == "taken" {
		return Invalid{}.Field("Name", "That name is taken")
	}
	p.Last = fmt.Sprintf("%d=%s", id, f.Name)
	return nil
}

var tasksFS = fstest.MapFS{"tasks.vuka.html": {Data: []byte(`<main>
  <p class="last">{Last}</p>
  <ul>
    for _, t := range List.Rows() {
      <li key={t.ID}>
        <ui.RowForm form="Rename" values={t} key={t.ID} onSubmit={Rename(t.ID)} submitLabel="Save"/>
      </li>
    }
  </ul>
</main>`)}}

// A form in a stream row is the event's last parameter's struct: built from
// the row's record at each render, checked as it is submitted.
func TestFormInStreamRows(t *testing.T) {
	srv, c := formPage(t, tasksFS, "/tasks", &Tasks{})
	page := get(t, c, srv.URL+"/tasks")
	for _, want := range []string{`value="one"`, `value="two"`, `data-vk-row-form`} {
		if !strings.Contains(page, want) {
			t.Fatalf("the page lacks %q:\n%s", want, page)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, page), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["type"] == "error" {
		t.Fatalf("join: %v", m)
	}
	submit := func(ref int, name string) string {
		send(t, ctx, ws, map[string]any{"type": "event", "ref": ref, "event": "submit", "target": "c1:vkrow~Rename~Rename", "args": []any{2}, "form": map[string][]string{
			"Name": {name}, "_vk_form": {"rename-form-2"}, "_vk_row": {"2"}}})
		var out strings.Builder
		for i := 0; i < 4; i++ {
			b, _ := json.Marshal(read(t, ctx, ws))
			out.Write(b)
			if strings.Contains(out.String(), `"ref":`+fmt.Sprint(ref)) {
				break
			}
		}
		return out.String()
	}
	if got := submit(2, ""); strings.Contains(got, "2=") {
		t.Fatalf("a failing row form ran the handler: %s", got)
	}
	if got := submit(3, "taken"); !strings.Contains(got, "That name is taken") {
		t.Fatalf("the handler's field error: %s", got)
	}
	if got := submit(4, "Zed"); !strings.Contains(got, "2=Zed") {
		t.Fatalf("a passing row form: %s", got)
	}
}

var chainFS = fstest.MapFS{"join.vuka.html": {Data: []byte(`<main>
  <ui.Form for={Signup} onSubmit={Save} onSuccess={ui.JS.Hide(ui.Sel("#dialog"))} onError={ui.JS.Show(ui.Sel("#help"))}/>
</main>`)}}

// A form's onSuccess, onError and onInvalid are ui.JS chains the browser runs
// after a submit.
func TestFormOutcomeChains(t *testing.T) {
	srv, c := formPage(t, chainFS, "/join", &Join{})
	page := get(t, c, srv.URL+"/join")
	for _, want := range []string{`data-vk-js-vksuccess=`, `data-vk-js-vkerror=`, `#dialog`, `#help`} {
		if !strings.Contains(page, want) {
			t.Fatalf("the page lacks %q:\n%s", want, page)
		}
	}
}

type PhotoForm struct {
	Caption string
	Avatar  FormFile `accept:"image/*,.txt" max:"1KB" validate:"required"`
}

type Photos struct {
	Page
	Form  Form[PhotoForm]
	Saved string
}

func (p *Photos) Save(ctx context.Context, f PhotoForm) error {
	r, err := f.Avatar.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	b, _ := io.ReadAll(r)
	p.Saved = fmt.Sprintf("%s|%s|%d|%s|%s", f.Caption, f.Avatar.Name, f.Avatar.Size, f.Avatar.Type, b)
	p.PushNavigate("/photos?saved=" + p.Saved)
	return nil
}

var photosFS = fstest.MapFS{"photos.vuka.html": {Data: []byte(`<ui.Form for={Form} onSubmit={Save}/>`)}}

// A file field is a form's own: the browser sends it ahead, or without
// script with the post, and the submit's event reads it.
func TestFormFileField(t *testing.T) {
	srv, c := formPage(t, photosFS, "/photos", &Photos{})
	page := get(t, c, srv.URL+"/photos")
	for _, want := range []string{`type="file"`, `accept="image/*,.txt"`, `name="_vk_upload.Avatar"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %q:\n%s", want, page)
		}
	}
	body := func(caption string, file []byte) (string, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for _, m := range hiddenRE.FindAllStringSubmatch(page, -1) {
			mw.WriteField(m[1], html.UnescapeString(m[2]))
		}
		mw.WriteField("Caption", caption)
		if file != nil {
			fw, _ := mw.CreateFormFile("_vk_file.Avatar", "note.txt")
			fw.Write(file)
		}
		mw.Close()
		return buf.String(), mw.FormDataContentType()
	}
	post := func(caption string, file []byte) (int, string, string) {
		b, ct := body(caption, file)
		res, err := c.Post(srv.URL+"/photos", ct, strings.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Location"), string(out)
	}
	if status, _, out := post("hello", nil); status != 422 {
		t.Fatalf("a form without its required file: %d\n%s", status, out)
	}
	page = get(t, c, srv.URL+"/photos")
	status, loc, out := post("hello", []byte("file bytes"))
	if status != 303 || !strings.Contains(loc, "hello|note.txt|10|text/plain; charset=utf-8|file bytes") {
		t.Fatalf("a form with its file: %d %q\n%s", status, loc, out)
	}
}
