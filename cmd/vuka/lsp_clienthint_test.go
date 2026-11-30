package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

const hintMain = `package main

import "lsptest/cards"

var _ cards.Card

func main() {}
`

const hintCard = `<script lang="go">
package cards

import "github.com/vuka-lang/ui/v2"

// Card is a count and a toggle.
type Card struct {
	Count int
	open  ui.State[bool]
}
</script>

<p hidden={!open}>{Count}</p>
`

const hintBadge = `<script lang="go">
package cards

// Badge is a label.
type Badge struct {
	Label string
}

func (b *Badge) Upper() string { return b.Label }
</script>

<span>{Upper()}</span>
`

// TestLSPClientHint: a component whose markup reads only its props,
// states and helpers, without @ui.Client, is a hint (severity 4) at its
// type, whose quick fix writes the attribute; one that reads a method
// has none.
func TestLSPClientHint(t *testing.T) {
	c, dir, _ := startLSPWithMod(t, map[string]string{"main.go": hintMain, "cards/card.vuka.html": hintCard, "cards/badge.vuka.html": hintBadge}, nil)
	uri := pathToURI(filepath.Join(dir, "cards", "card.vuka.html"))
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
		"uri": uri, "languageId": "vuka-html", "version": 1, "text": hintCard}})
	var hint map[string]any
	c.waitDiags(uri, func(ds []any) bool {
		for _, d := range ds {
			if m, ok := d.(map[string]any); ok && strings.Contains(m["message"].(string), "qualifies for @ui.Client") {
				hint = m
				return true
			}
		}
		return false
	})
	if hint["severity"] != float64(4) || hint["code"] != "H0372" || hint["codeDescription"] != nil {
		t.Fatalf("hint: %v", hint)
	}
	if r, _ := json.Marshal(hint["range"]); !strings.Contains(string(r), `"start":{"character":0,"line":6}`) {
		t.Errorf("hint range %s", r)
	}
	at := strings.Index(hintCard, "type Card")
	v := c.call("textDocument/codeAction", map[string]any{"textDocument": map[string]any{"uri": uri},
		"range":   lspRange{positionOf([]byte(hintCard), at), positionOf([]byte(hintCard), at)},
		"context": map[string]any{"diagnostics": []any{hint}, "only": []string{"quickfix"}}})
	b, _ := json.Marshal(v)
	var actions []struct {
		Title string `json:"title"`
		Edit  struct {
			DocumentChanges []struct {
				Edits []any `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	json.Unmarshal(b, &actions)
	fixed := ""
	for _, a := range actions {
		if a.Title == "Add @ui.Client" && len(a.Edit.DocumentChanges) == 1 {
			fixed = applyEdits(hintCard, a.Edit.DocumentChanges[0].Edits)
		}
	}
	if !strings.Contains(fixed, "// Card is a count and a toggle.\n@ui.Client\ntype Card struct") {
		t.Errorf("no Add @ui.Client fix: %s\n%s", b, fixed)
	}

	buri := pathToURI(filepath.Join(dir, "cards", "badge.vuka.html"))
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
		"uri": buri, "languageId": "vuka-html", "version": 1, "text": hintBadge}})
	c.waitDiags(buri, func(ds []any) bool { return len(ds) == 0 })
}
