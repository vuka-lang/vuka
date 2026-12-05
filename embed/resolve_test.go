package embed

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// Greeter stands in for a host framework's service.
type Greeter struct{ Word string }

type Hello struct {
	Page
	Who     string
	Greeter *Greeter // injected: a non-marker pointer field is a dependency
}

func (h *Hello) Mount(ctx context.Context) error {
	h.Who = h.Greeter.Word
	return nil
}

var helloFS = fstest.MapFS{"hello.vuka.html": {Data: []byte(`<main><p class="who">{Who}</p></main>`)}}

// A Resolve adapter supplies injected fields per call from the host app's
// own container — no Provide anywhere.
func TestResolveInjectsPerCall(t *testing.T) {
	calls := 0
	app, err := New(Pages(helloFS), Resolve(func(ctx context.Context, rt reflect.Type) (any, bool) {
		if rt == reflect.TypeOf((*Greeter)(nil)) {
			calls++
			return &Greeter{Word: "resolved"}, true
		}
		return nil, false
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/hello", app.Page(&Hello{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/hello")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(b), "resolved") {
		t.Fatalf("GET /hello: %d\n%s", res.StatusCode, b)
	}
	if calls == 0 {
		t.Fatal("the resolver was never asked")
	}
}

// Without a resolver, an injected field nothing provides fails the build
// with the type and the fix named.
func TestUnresolvedDepFailsTheBuild(t *testing.T) {
	app, err := New(Pages(helloFS))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Hello{})
	err = app.Ready(context.Background())
	if err == nil {
		t.Fatal("an unprovided dependency built")
	}
	for _, want := range []string{"Hello.Greeter", "*embed.Greeter", "embed.Provide", "embed.Resolve"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error doesn't say %q:\n%v", want, err)
		}
	}
}

// With a resolver that doesn't know the type either, the call fails
// naming the type and the fix (the build can't ask the container early).
func TestResolverMissFailsTheCall(t *testing.T) {
	app, err := New(Pages(helloFS), Dev(), Resolve(func(ctx context.Context, rt reflect.Type) (any, bool) {
		return nil, false
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/hello", app.Page(&Hello{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/hello")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode == 200 {
		t.Fatalf("a miss served 200:\n%s", b)
	}
}
