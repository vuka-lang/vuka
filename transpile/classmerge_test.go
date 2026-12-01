package transpile_test

import (
	"strings"
	"testing"
)

// TestClassAdditiveForms: class:"extra classes" and a bare class:name add to
// an element's class and pass through to the template; on an element with no
// class they are refused with the plain spelling.
func TestClassAdditiveForms(t *testing.T) {
	page := func(markup string) map[string]string {
		return map[string]string{"page.vuka.html": strings.Replace(fallPage, "@@", markup, 1), "card.vuka.html": fallCard}
	}
	for name, c := range map[string]struct{ markup, want string }{
		"quoted extras":             {`<p class={p.Hint} class:"w-12 text-sm">x</p>`, `class:="w-12 text-sm"`},
		"bare always-on class":      {`<p class="row" class:w-12>x</p>`, `class:w-12`},
		"a second class":            {`<p class="w-12" class={p.Hint}>x</p>`, `class="w-12" class={p.Hint}`},
		"class list":                {`<p class={p.Hint, "w-12 text-sm"}>x</p>`, `MergeClasses(p.Hint, "w-12 text-sm")`},
		"class list on a component": {`<Card class={p.Hint, "mt-4"}>a</Card>`, `MergeClasses(p.Hint, "mt-4")`},
	} {
		src, err := compileFiles(page(c.markup))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !strings.Contains(src, c.want) {
			t.Errorf("%s: the template lost it; want %q in:\n%s", name, c.want, pick(src, "<p"))
		}
	}
	for name, c := range map[string]struct{ markup, want string }{
		"extras with no class":      {`<p class:"w-12 text-sm">x</p>`, "adds classes to the element's class"},
		"bare toggle with no class": {`<p class:w-12>x</p>`, "adds a class to the element's class"},
	} {
		if _, err := compileFiles(page(c.markup)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want …%s…", name, err, c.want)
		}
	}
}

// pick is the lines of src holding sub, for a failure's message.
func pick(src, sub string) string {
	var out []string
	for _, l := range strings.Split(src, "\n") {
		if strings.Contains(l, sub) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
