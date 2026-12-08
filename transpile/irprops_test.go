package transpile_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
)

func propsBuild(t *testing.T, page string, ps ...transpile.HostParam) (string, error) {
	t.Helper()
	b, err := transpile.EmitHost(
		[]transpile.HostTemplate{{Name: "pages/index.vuka.html", Src: []byte(page)}},
		[]transpile.HostTemplate{{Name: "components/pill.vuka.html", Src: []byte(`<i id={ID} data-t={Tone}>{Tone}</i>`), Params: ps}})
	if err != nil {
		return "", err
	}
	return string(mustJSON(t, b.Pages["pages/index.vuka.html"])), nil
}

var toneEnum = &transpile.HostEnum{Type: "design.Tone", Values: []transpile.HostEnumValue{{Name: "ToneNeutral", Value: "neutral"}, {Name: "ToneDanger", Value: "danger"}}}

func TestPropEnumRefusesAValueOfNoConstant(t *testing.T) {
	ps := []transpile.HostParam{{Name: "Tone", Type: "string", Enum: toneEnum}, {Name: "ID", Type: "string"}}
	if _, err := propsBuild(t, `<components.Pill tone="danger"/>`, ps...); err != nil {
		t.Fatal(err)
	}
	_, err := propsBuild(t, `<components.Pill tone="dnager"/>`, ps...)
	var list transpile.ErrorList
	if !errors.As(err, &list) || len(list) != 1 || list[0].Code != "E0196" || !strings.Contains(err.Error(), `"dnager" is no design.Tone`) || !strings.Contains(err.Error(), `"danger"`) {
		t.Fatalf("an unknown value: %v", err)
	}
	open := *toneEnum
	open.Open = true
	ps[0].Enum = &open
	if _, err := propsBuild(t, `<components.Pill tone="teal"/>`, ps...); err != nil {
		t.Fatalf("an open type takes any value: %v", err)
	}
}

func TestPropOmittedArgs(t *testing.T) {
	ps := []transpile.HostParam{{Name: "Tone", Type: "string", Default: "neutral", HasDefault: true}, {Name: "ID", Type: "string", AutoID: true}}
	got, err := propsBuild(t, `<components.Pill/>`, ps...)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Tone":{"lit":"neutral"}`, `"ID":{"op":"autoid","args":[{"lit":"pages/index.vuka.html:`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	got, _ = propsBuild(t, `<components.Pill tone="" id="x"/>`, ps...)
	if !strings.Contains(got, `"Tone":{"lit":""}`) || !strings.Contains(got, `"ID":{"lit":"x"}`) {
		t.Errorf("a tag that sets a prop sets what it says: %s", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
