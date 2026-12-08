package vukalaravel

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// ctx.can(ability, record) follows the framework's policy for the record:
// true for its owner, false for anyone else.
func TestCanOfARecordFollowsThePolicy(t *testing.T) {
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()

	ada, _, _ := signedIn(t, srv)
	page := fetch(t, ada, srv.URL+"/profile")
	if !strings.Contains(page, "edit 1") || strings.Contains(page, "edit 2") {
		t.Fatalf("the owner of order 1:\n%s", page)
	}

	grace, _, _ := signedInAs(t, srv, "/login-as-grace")
	page = fetch(t, grace, srv.URL+"/profile")
	if strings.Contains(page, "edit 1") || !strings.Contains(page, "edit 2") {
		t.Fatalf("the owner of order 2:\n%s", page)
	}
}

// An unknown ability is an error of the page, never a silent no.
func TestCanWithoutAPolicyFails(t *testing.T) {
	app, _ := newApp(t, func(c *Config[TUser]) { c.Policies = nil })
	srv := httptest.NewServer(app)
	defer srv.Close()
	client, _, _ := signedIn(t, srv)
	res, err := client.Get(srv.URL + "/profile")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode == 200 {
		t.Fatal("a page asking for a record ability rendered with no policies")
	}
}

// A Laravel handler validates a form and redirects back with the errors and
// the old input flashed: the vuka page it lands on shows both, once.
func TestValidationErrorsAndOldInputShowOnTheVukaPage(t *testing.T) {
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()
	client, _, _ := signedIn(t, srv)
	page := fetch(t, client, srv.URL+"/profile")
	csrf := csrfOf(t, page)

	req, _ := http.NewRequest("POST", srv.URL+"/save-profile", strings.NewReader(url.Values{"name": {""}, "note": {"a <draft> note"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-TOKEN", csrf)
	req.Header.Set("Referer", srv.URL+"/profile")
	res, err := client.Do(req) // follows the redirect back to /profile
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != 200 {
		t.Fatalf("POST /save-profile: %d\n%s", res.StatusCode, body)
	}
	for _, w := range []string{"vk-summary", "The name field is required.", "aria-invalid", `>a &lt;draft&gt; note</textarea>`} {
		if !strings.Contains(body, w) {
			t.Errorf("missing %s\n%s", w, body)
		}
	}

	// shown once: the next visit is clean
	if again := fetch(t, client, srv.URL+"/profile"); strings.Contains(again, "vk-summary") || strings.Contains(again, "draft") {
		t.Errorf("the errors survived a second visit\n%s", again)
	}
}

// The same through a plain form: one with no submit binding, posting to
// the Laravel handler, which validates and redirects back. The errors and
// the old input show on it, beside its named controls, and not on the
// page's other form.
func TestValidationErrorsAndOldInputShowOnAPlainForm(t *testing.T) {
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()
	client, _, _ := signedIn(t, srv)
	csrf := formTokenOf(t, fetch(t, client, srv.URL+"/settings"))

	req, _ := http.NewRequest("POST", srv.URL+"/save-settings", strings.NewReader(url.Values{"name": {""}, "note": {"a <draft> note"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-TOKEN", csrf)
	req.Header.Set("Referer", srv.URL+"/settings")
	res, err := client.Do(req) // follows the redirect back to /settings
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != 200 {
		t.Fatalf("POST /save-settings: %d\n%s", res.StatusCode, body)
	}
	for _, w := range []string{"vk-summary", "The name field is required.", "aria-invalid", `>a &lt;draft&gt; note</textarea>`} {
		if !strings.Contains(body, w) {
			t.Errorf("missing %s\n%s", w, body)
		}
	}
	if strings.Contains(body, "data-vk-form") || !strings.Contains(body, `<form class="search" method="get" action="/board"><input name="q">`) {
		t.Errorf("a runtime form, or the search form changed\n%s", body)
	}
	if again := fetch(t, client, srv.URL+"/settings"); strings.Contains(again, "vk-summary") || strings.Contains(again, "draft") {
		t.Errorf("the errors survived a second visit\n%s", again)
	}
}

// formTokenOf is the token a document's plain form carries, as the markup
// writes it with {csrfToken}.
func formTokenOf(t *testing.T, page string) string {
	t.Helper()
	const mark = `name="_token" value="`
	i := strings.Index(page, mark)
	if i < 0 {
		t.Fatalf("the form carries no token:\n%s", page)
	}
	rest := page[i+len(mark):]
	return rest[:strings.Index(rest, `"`)]
}
