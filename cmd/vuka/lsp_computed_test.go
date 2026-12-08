package main

import (
	"strings"
	"testing"
)

// TestLSPEmbedComputedMethods: a value-returning method of the page's
// struct is called from its markup — {Crumbs()}, if IsActive("/x") — and
// hovers, jumps and completes as a name of the page does; it is no event, so
// it makes no component live.
func TestLSPEmbedComputedMethods(t *testing.T) {
	src := lspImportsApp["resources/pages/counter.vuka.html"]
	text := strings.Replace(src, "<main>", "<main>\n  <p>{Crumbs()}</p>\n  if IsActive(\"/counter\") {\n    <b>here</b>\n  }", 1)
	c, dir, uri := openImportsPage(t, text)
	c.waitDiags(uri, func(ds []any) bool {
		if len(ds) > 0 {
			t.Errorf("diagnostics on a page calling its computed methods: %s", jsonOf(ds))
		}
		return true
	})
	h := jsonOf(c.call("textDocument/hover", importsAt(uri, text, "Crumbs()", 2)))
	if !strings.Contains(h, "Crumbs() []string") || !strings.Contains(h, "Crumbs is the page's trail.") {
		t.Errorf("hover on a computed method: %s", h)
	}
	h = jsonOf(c.call("textDocument/hover", importsAt(uri, text, "IsActive(", 2)))
	if !strings.Contains(h, "IsActive(path string) bool") {
		t.Errorf("hover on a computed method with arguments: %s", h)
	}
	d := jsonOf(c.call("textDocument/definition", importsAt(uri, text, "IsActive(", 2)))
	if !strings.Contains(d, "pages/counter.go") {
		t.Errorf("definition of a computed method: %s", d)
	}
	typed := strings.Replace(text, "{Crumbs()}", "{Cr}", 1)
	setText(c, uri, 2, typed)
	if got := importLabels(c.call("textDocument/completion", importsAt(uri, typed, "{Cr}", 3))); !strings.Contains(got, ",Crumbs,") || !strings.Contains(got, ",IsActive,") {
		t.Errorf("completion of the page's names lacks its computed methods: %s", got)
	}
	_ = dir
}

func TestEmbedTypeSeparatesComputedMethods(t *testing.T) {
	typ := &embedType{methods: []embedMethod{{name: "Crumbs", computed: true}, {name: "Save"}}}
	if live, why := typ.live(); !live || why != "the event Save" {
		t.Errorf("an event makes it live: %v %s", live, why)
	}
	only := &embedType{methods: []embedMethod{{name: "Crumbs", computed: true}, {name: "Total", computed: true}}}
	if live, _ := only.live(); live {
		t.Error("computed methods alone make a component live")
	}
	if got := strings.Join(only.computed(), ","); got != "Crumbs,Total" {
		t.Errorf("%s", got)
	}
}
