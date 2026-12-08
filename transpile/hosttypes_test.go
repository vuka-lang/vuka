package transpile

import (
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// typedPage is a page struct's type: Tiles []Tile with JSON names.
func typedPage() *HostType {
	str := &HostType{Name: "string", Kind: TypeBasic}
	tile := &HostType{Name: "pages.Tile", Kind: TypeStruct, Fields: []HostField{{"Label", "label", str}, {"Icon", "icon", str}, {"secret", "", str}}}
	tile.Methods = []HostMethod{{"Upper", str}}
	return &HostType{Name: "pages.Dashboard", Kind: TypeStruct,
		Fields:  []HostField{{"Tiles", "Tiles", &HostType{Name: "[]pages.Tile", Kind: TypeList, Elem: tile}}, {"Free", "Free", &HostType{Name: "any", Kind: TypeAny}}},
		Methods: []HostMethod{{"First", tile}}}
}

func typedIR(t *testing.T, src string) (string, error) {
	t.Helper()
	b, err := EmitHost([]HostTemplate{{Name: "pages/d.vuka.html", Src: []byte(src), GoHost: true, Type: typedPage(), Methods: []string{"First"}}}, nil)
	if err != nil {
		return "", err
	}
	out, _ := hostir.Marshal(b.Pages["pages/d.vuka.html"], "")
	return string(out), nil
}

func TestTypedPathsAreWrittenByStateNames(t *testing.T) {
	got, err := typedIR(t, "for i, t := range Tiles {\n<p key={t.Label}>{i}{t.Label}{Tiles[0].Icon}{First().Upper()}{Free.any.thing}</p>\n}\nx := First()\n<b>{x.Icon}</b>")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"key":["label"]`, `"p":["t","label"]`, `{"lit":"icon"}`, `"then":[{"method":"Upper"`, `["Free","any","thing"]`, `"p":["x","icon"]`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s\n%s", want, got)
		}
	}
}

func TestTypedPathErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"for _, t := range Tiles {\n<p>{t.label}</p>\n}", "2:7: t.label: markup reads pages.Tile's field by its Go name, Label; did you mean t.Label?"},
		{"for _, t := range Tiles {\n<p>{t.Lable}</p>\n}", "pages.Tile has no field or method Lable; did you mean t.Label?"},
		{"for _, t := range Tiles {\n<p>{t.secret}</p>\n}", "field secret isn't in the page's state"},
		{"<p>{First().label}</p>", "pages.Tile has no field label; did you mean Label?"},
		{"<p>{Tiles[0].lable}</p>", "did you mean Tiles[0].Label?"},
	} {
		_, err := typedIR(t, c.src)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v\nwant %s", c.src, err, c.want)
		}
	}
}

// Without a type (a host whose code isn't Go) paths stay as written.
func TestUntypedPathsStayAsWritten(t *testing.T) {
	got := irOf(t, "for _, t := range Tiles {\n<p>{t.label}{t.Label}</p>\n}")
	if !strings.Contains(got, `["t","label"]`) || !strings.Contains(got, `["t","Label"]`) {
		t.Fatal(got)
	}
}

func TestComponentOnlyImportIsNoImportOfItsComponents(t *testing.T) {
	src := "<script lang=\"go\">\nimport \"app/pages/components\"\n</script>\n<components.Card/>"
	_, err := EmitHost([]HostTemplate{{Name: "pages/d.vuka.html", Src: []byte(src), GoHost: true}}, []HostTemplate{{Name: "components/card.vuka.html", Src: []byte("<i>c</i>")}})
	if err == nil || !strings.Contains(err.Error(), `"app/pages/components" is imported for its components, and components are placed as tags, no import needed`) {
		t.Fatalf("%v", err)
	}
}
