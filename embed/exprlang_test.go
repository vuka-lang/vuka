package vuka

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

type ExprRow struct {
	Name string
	N    int
}

type ExprOrder struct {
	ID  int
	Ref string
}

type ExprPage struct {
	Orders []ExprOrder
	Component
	N     int
	F     float64
	Names []string
	Rows  []ExprRow
	M     map[string]string
	Kind  string
	Ok    bool
}

// exprBody renders a page whose markup is src as plain HTTP does and
// returns its body between <main> and </main>.
func exprBody(t *testing.T, src string) string {
	t.Helper()
	app, err := New(Pages(fstest.MapFS{"exprpage.vuka.html": {Data: []byte("<main>\n" + src + "\n</main>")}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&ExprPage{N: 7, F: 2.5, Names: []string{"a", "b", "c"}, Rows: []ExprRow{{"x", 1}, {"y", 2}}, Orders: []ExprOrder{{1, "A-1"}, {2, "B-2"}}, M: map[string]string{"k": "v"}, Kind: "b", Ok: true}, Route("/"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	m := regexp.MustCompile(`(?s)<main[^>]*>(.*)</main>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no <main> in\n%s", body)
	}
	return strings.TrimSpace(m[1])
}

func TestExpressionLanguage(t *testing.T) {
	raw, err := os.ReadFile("../transpile/testdata/exprlang/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, Src, Want string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if got := exprBody(t, tc.Src); got != tc.Want {
				t.Fatalf("got  %s\nwant %s", got, tc.Want)
			}
		})
	}
}

// A match on literals is the host build's, which the Go shape grammar has
// no .vuka.html form of.
func TestExpressionMatch(t *testing.T) {
	src := "{match Kind {\ncase \"a\":\n<i>a</i>\ncase \"b\" if !Ok:\n<i>b!</i>\ncase _:\n<i>rest</i>\n}}"
	if got := exprBody(t, src); got != "<i>rest</i>" {
		t.Fatal(got)
	}
}
