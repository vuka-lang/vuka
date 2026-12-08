package transpile

import (
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

func withHooks(t *testing.T, e irElementHook, a irAttrHook) {
	t.Helper()
	oe, oa := irElementHooks, irAttrHooks
	t.Cleanup(func() { irElementHooks, irAttrHooks = oe, oa })
	if e != nil {
		onElement(e)
	}
	if a != nil {
		onAttr(a)
	}
}

// A feature's hooks write elements and attributes the writer would refuse,
// and leave every other element and attribute to it.
func TestElementAndAttrHooks(t *testing.T) {
	withHooks(t,
		func(w *irWriter, b *irBuilder, el *jsxElem) bool {
			if el.tag != "marquee" {
				return false
			}
			b.static("<hooked-element/>")
			return true
		},
		func(w *irWriter, b *irBuilder, el *jsxElem, a *jsxAttr) bool {
			if a.name != "data-x" {
				return false
			}
			b.static(` data-hooked="1"`)
			return true
		})
	tree, err := EmitIR("hooks.vuka.html", []byte(`<div data-x="a" class="c"><marquee>m</marquee><p>kept</p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hostir.Marshal(tree, "")
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, want := range []string{`data-hooked=\"1\"`, `<hooked-element/>`, `<p>kept</p>`} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %s in %s", want, got)
		}
	}
	if strings.Contains(got, "data-x") || strings.Contains(got, "marquee") {
		t.Fatalf("a hooked name was written as is: %s", got)
	}
}
