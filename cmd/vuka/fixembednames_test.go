package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixEmbedNames(t *testing.T) {
	dir := t.TempDir()
	mod, sum := testModule(t, "lsptest")
	files := map[string]string{
		"go.mod":                              embedModFile(mod),
		"go.sum":                              sum,
		"pages/dashboard.go":                  lspTypedApp["pages/dashboard.go"],
		"resources/pages/dashboard.vuka.html": "<main>\n  for _, t := range Tiles {\n    <p title={t.icon}>{t.label} {t.VALUE} {t.lable}</p>\n  }\n</main>\n",
	}
	for name, src := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	changes, err := fixEmbedNames(&fixModule{root: dir})
	if err != nil || len(changes) != 1 {
		t.Fatalf("changes: %d, %v", len(changes), err)
	}
	if err := changes[0].apply(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "resources/pages/dashboard.vuka.html"))
	if !strings.Contains(string(b), `<p title={t.Icon}>{t.Label} {t.Value} {t.lable}</p>`) {
		t.Fatalf("markup:\n%s", b)
	}
	again, err := fixEmbedNames(&fixModule{root: dir})
	if err != nil || len(again) != 0 {
		t.Fatalf("not idempotent: %v %d", err, len(again))
	}
}
