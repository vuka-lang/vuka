package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

const lspDirectivesTemplate = `package main

// Orders is a list an admin sees more of.
type Orders struct {
	Admin bool
	Lines []int
}

func (o Orders) Big(n int) bool { return n > 100 }
<section>
  <h2 vuka:if={Admin} class="title">Orders</h2>
  for _, n := range Lines {
    <i vuka:if={Big(n)}>{n}</i>
  }
</section>
`

// TestLSPDirectives: vuka:if is lowered to a block before anything reads
// the template, its condition moved to the block's header; hover,
// definition and completion inside its braces still land on what is
// written there.
func TestLSPDirectives(t *testing.T) {
	c, dir, _ := startLSPWith(t, map[string]string{"orders.go": lspHTMLGo, "orders.vuka.html": lspDirectivesTemplate})
	uri := pathToURI(filepath.Join(dir, "orders.vuka.html"))
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
		"uri": uri, "languageId": "vuka-html", "version": 1, "text": lspDirectivesTemplate}})
	c.waitDiags(uri, func(ds []any) bool { return len(ds) == 0 })
	at := func(src, needle string, delta int) map[string]any {
		return map[string]any{"textDocument": map[string]any{"uri": uri},
			"position": positionOf([]byte(src), strings.Index(src, needle)+delta)}
	}
	hover, _ := json.Marshal(c.call("textDocument/hover", at(lspDirectivesTemplate, "vuka:if={Admin}", 10)))
	if !strings.Contains(string(hover), "Admin bool") {
		t.Errorf("hover on Admin in vuka:if: %s", hover)
	}
	def, _ := json.Marshal(c.call("textDocument/definition", at(lspDirectivesTemplate, "vuka:if={Big(n)}", 10)))
	if !strings.Contains(string(def), "orders.vuka.html") || !strings.Contains(string(def), `"line":8`) {
		t.Errorf("definition of Big in vuka:if: %s", def)
	}
	def, _ = json.Marshal(c.call("textDocument/definition", at(lspDirectivesTemplate, "vuka:if={Big(n)}", 14)))
	if !strings.Contains(string(def), "orders.vuka.html") || !strings.Contains(string(def), `"start":{"character":9,"line":11}`) {
		t.Errorf("definition of the loop's n in vuka:if: %s", def)
	}

	typing := strings.Replace(lspDirectivesTemplate, "vuka:if={Admin}", "vuka:if={Adm}", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 2},
		"contentChanges": []any{map[string]any{"text": typing}}})
	b, _ := json.Marshal(c.call("textDocument/completion", at(typing, "vuka:if={Adm}", 12)))
	if !strings.Contains(string(b), `"Admin"`) {
		t.Errorf("completion in vuka:if: no Admin in %.400s", b)
	}
}
