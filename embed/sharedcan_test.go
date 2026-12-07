package embed

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type Orders struct {
	Page
	Orders []Order
}

type Order struct {
	ID    int
	Owner string
}

func (o *Orders) Mount(ctx context.Context) error {
	o.Orders = []Order{{1, "7"}, {2, "8"}}
	return nil
}

var ordersFS = fstest.MapFS{"orders.vuka.html": {Data: []byte(`<main>
  <h1>{ctx.shared.appName}</h1>
  for _, o := range Orders {
    <p>{o.ID}
    if ctx.can("update", o) {
      <a class="edit">edit</a>
    }
    </p>
  }
</main>`)}}

func getBody(t *testing.T, h http.Handler, path string) string {
	t.Helper()
	srv := httptest.NewServer(h)
	defer srv.Close()
	res, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET %s: %d\n%s", path, res.StatusCode, b)
	}
	return string(b)
}

func newOrdersApp(t *testing.T, opts ...Option) *App {
	t.Helper()
	app, err := New(append([]Option{Pages(ordersFS)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	return app
}

// ctx.shared reads the app's shared data; ctx.can(ability, record) is the
// program's policy, asked with each record as the template holds it.
func TestSharedAndCanOfARecord(t *testing.T) {
	var asked []string
	app := newOrdersApp(t,
		Shared(func(ctx context.Context) (map[string]any, error) { return map[string]any{"appName": "Portal"}, nil }, "appName"),
		Can(func(ctx context.Context, ability string, record any) (bool, error) {
			rec := record.(map[string]any)
			asked = append(asked, ability)
			return ability == "update" && rec["Owner"] == "7", nil
		}))
	body := getBody(t, app.Page(&Orders{}), "/orders")
	if !strings.Contains(body, "<h1>Portal</h1>") {
		t.Fatalf("ctx.shared:\n%s", body)
	}
	if n := strings.Count(body, `class="edit"`); n != 1 || !strings.Contains(body, `<p>1`) {
		t.Fatalf("a policy per record (%d edits):\n%s", n, body)
	}
	if len(asked) != 2 {
		t.Fatalf("asked %v", asked)
	}
}

func TestSharedTypedAndReserved(t *testing.T) {
	if _, err := New(Pages(ordersFS), Context("shared", func(context.Context) (map[string]any, error) { return nil, nil })); err == nil || !strings.Contains(err.Error(), "embed.Shared") {
		t.Fatalf("Context(shared): %v", err)
	}
	// a member no declared field names fails the markup's build, with the fields
	app, err := New(Pages(ordersFS), Shared(func(context.Context) (map[string]any, error) { return nil, nil }, "title"))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Orders{})
	err = app.Ready(context.Background())
	if err == nil || !strings.Contains(err.Error(), "appName") || !strings.Contains(err.Error(), "title") {
		t.Fatalf("a read of a field Shared doesn't list: %v", err)
	}
}

// Without embed.Can a record ability is an error, not a silent no.
func TestCanWithoutPolicies(t *testing.T) {
	app := newOrdersApp(t, Shared(func(ctx context.Context) (map[string]any, error) { return map[string]any{"appName": "x"}, nil }))
	srv := httptest.NewServer(app.Page(&Orders{}))
	defer srv.Close()
	res, err := http.Get(srv.URL + "/orders")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode == 200 && !strings.Contains(string(b), "embed.Can") {
		t.Fatalf("a record ability with no policies rendered:\n%s", b)
	}
}

type Signup struct {
	Page
}

type SignupForm struct{ Title string }

func (s *Signup) Save(ctx context.Context, f SignupForm) error { return nil }

var signupFS = fstest.MapFS{"signup.vuka.html": {Data: []byte(`<main>
  <form class="f" onSubmit={Save()}>
    <input name="title"/>
    <textarea name="note"></textarea>
    <button>save</button>
  </form>
</main>`)}}

// Feedback is what a redirect from a form's handler left: the page shows
// the errors on its form and the old input in its controls.
func TestFeedbackAtMount(t *testing.T) {
	app, err := New(Pages(signupFS), Feedback(func(ctx context.Context) (map[string][]string, map[string]any) {
		return map[string][]string{"title": {"The title field is required."}}, map[string]any{"title": "", "note": "kept <text>"}
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	body := getBody(t, app.Page(&Signup{}), "/signup")
	for _, w := range []string{"The title field is required.", `<input name="title" value=`, `>kept &lt;text&gt;</textarea>`, "data-vk-form"} {
		if !strings.Contains(body, w) {
			t.Errorf("missing %s\n%s", w, body)
		}
	}
}
