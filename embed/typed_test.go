package vuka

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

type TypedTile struct {
	Label string `json:"label"`
	Icon  string `json:"icon"`
	Value string `json:"value"`
	Meta  *TypedMeta
	note  string
}

type TypedMeta struct {
	Owner string `json:"owner_name"`
	Tags  map[string]TypedTag
}

type TypedTag struct{ Color string }

type TypedStats struct {
	Orders struct {
		Total int `json:"total"`
	} `json:"orders"`
}

type TypedPage struct {
	Component
	Tiles []TypedTile
	Stats TypedStats
	ByKey map[string]TypedTile
	Free  any
}

func (p TypedPage) First() TypedTile { return p.Tiles[0] }

func (t TypedTile) Upper() string { return strings.ToUpper(t.Label) }

func typedApp(t *testing.T, src string) (string, error) {
	t.Helper()
	app, err := New(Pages(fstest.MapFS{"typedpage.vuka.html": {Data: []byte(src)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	page := &TypedPage{
		Tiles: []TypedTile{{Label: "Posts", Icon: "user", Value: "3", Meta: &TypedMeta{Owner: "ann", Tags: map[string]TypedTag{"hot": {"red"}}}}},
		ByKey: map[string]TypedTile{"a": {Label: "A"}},
		Free:  map[string]any{"anything": 1},
	}
	page.Stats.Orders.Total = 9
	h := app.Page(page, Route("/"))
	if err := app.Ready(context.Background()); err != nil {
		return "", err
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux), nil
}

func TestTypedReadsGoNames(t *testing.T) {
	body, err := typedApp(t, "<main>\nfor i, t := range Tiles {\n<p key={t.Label}>{i}:{t.Label}/{t.Icon}/{t.Value}/{t.Meta.Owner}/{t.Meta.Tags[\"hot\"].Color}</p>\n}\n<b>{Stats.Orders.Total}</b><i>{ByKey[\"a\"].Label}</i><u>{Free.anything}</u>\nx := First()\n<s>{x.Label}</s><q>{First().Upper()}</q>\n</main>")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"0:Posts/user/3/ann/red</p>", "<b>9</b>", "<i>A</i>", "<u>1</u>", "<s>Posts</s>", "<q>POSTS</q>"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s in\n%s", want, body)
		}
	}
}

func TestTypedReadErrors(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"a JSON spelling", "for _, t := range Tiles {\n<p>{t.label}</p>\n}", "typedpage.vuka.html:2:7: t.label: markup reads vuka.TypedTile's field by its Go name, Label; did you mean t.Label?"},
		{"a typo", "for _, t := range Tiles {\n<p>{t.lable}</p>\n}", "vuka.TypedTile has no field or method lable; did you mean t.Label?"},
		{"nested", "<p>{Stats.Orders.totl}</p>", "has no field or method totl; did you mean Stats.Orders.Total?"},
		{"a pointer's field", "for _, t := range Tiles {\n<p>{t.Meta.owner_name}</p>\n}", "did you mean t.Meta.Owner?"},
		{"a map's element", "<p>{ByKey[\"a\"].label}</p>", "did you mean ByKey[\"a\"].Label?"},
		{"an unexported field", "for _, t := range Tiles {\n<p>{t.note}</p>\n}", "field note isn't in the page's state"},
		{"a member of a string", "for _, t := range Tiles {\n<p>{t.Label.Size}</p>\n}", "is a string, which has no member Size"},
		{"a let's member", "x := First()\n<p>{x.Lable}</p>", "did you mean x.Label?"},
		{"a method's result", "<p>{First().Lable}</p>", "vuka.TypedTile has no field Lable; did you mean Label?"},
		{"a loop key", "for _, t := range Tiles {\n<p key={t.lable}>x</p>\n}", "did you mean t.Label?"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := typedApp(t, c.src)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Ready = %v\nwant %q", err, c.want)
			}
		})
	}
}

// A component's props and own state are typed as a page's fields are.
func TestTypedComponentReads(t *testing.T) {
	fsys := compFS()
	fsys["comphome.vuka.html"] = &fstest.MapFile{Data: []byte(`<components.TileCard/>`)}
	fsys["components/tile-card.vuka.html"] = &fstest.MapFile{Data: []byte(`<p>{Tile.label}</p>`)}
	_, err := compApp(t, fsys, &TileCard{})
	if err == nil || !strings.Contains(err.Error(), "did you mean Tile.Label") {
		t.Fatalf("Ready = %v", err)
	}
	fsys["components/tile-card.vuka.html"] = &fstest.MapFile{Data: []byte(`<p>{Tile.Label}</p>`)}
	if _, err := compApp(t, fsys, &TileCard{}); err != nil {
		t.Fatal(err)
	}
}

type TileCard struct {
	Component
	Tile TypedTile
}

// docs/ui/templates.md's loop, keyed by a field, type-checks as Go does: a
// misspelt member of the loop's item is an error naming the field.
func TestTypedDocLoop(t *testing.T) {
	src := "<ul>\nfor _, order := range Orders {\n<li key={order.ID}>{order.Ref}</li>\n}\n</ul>"
	if got := exprBody(t, src); !strings.Contains(got, ">A-1</li>") || !strings.Contains(got, ">B-2</li>") {
		t.Fatal(got)
	}
	app, err := New(Pages(fstest.MapFS{"exprpage.vuka.html": {Data: []byte(strings.Replace(src, "order.Ref", "order.Reff", 1))}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&ExprPage{}, Route("/"))
	if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "vuka.ExprOrder has no field or method Reff; did you mean order.Ref?") {
		t.Fatalf("Ready = %v", err)
	}
}
