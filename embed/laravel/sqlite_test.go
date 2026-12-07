package vukalaravel

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/db/sqlite"
)

// The engine links no SQLite driver of its own, so the framework's links
// into the same binary: a program that boots with SQLite and live pages
// panics at init ("Register called twice for driver sqlite") when they
// don't share one. Booting the app with the framework's driver is the test.
func TestSharesABinaryWithTheFrameworksSQLite(t *testing.T) {
	if sqlite.Driver == nil {
		t.Fatal("no driver")
	}
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()
	res, err := srv.Client().Get(srv.URL + "/board")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "a desk lamp") {
		t.Fatalf("GET /board: %d\n%s", res.StatusCode, body)
	}
}
