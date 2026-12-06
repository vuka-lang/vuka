package main

import (
	"bytes"
	"strings"
	"testing"
)

// The Language question is first: arrows (or a number) pick from the
// languages the scaffold ships; --lang answers it, so it isn't asked; and
// with nothing to ask (a pipe, CI, --yes) it is Go, as it always was.
func TestAskLang(t *testing.T) {
	for keys, want := range map[string]string{
		"\r":       "go",
		"\x1b[B\r": "python",
		"2\r":      "python",
	} {
		var out bytes.Buffer
		p := newPrompter(strings.NewReader(keys), &out, true)
		got, err := askLang(map[string]string{}, p)
		if err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", keys, got, err, want)
		}
		if !strings.Contains(out.String(), "Language") {
			t.Errorf("%q: the question wasn't asked:\n%q", keys, out.String())
		}
	}
	// Scripted lines through the numbered fallback.
	p := newPrompter(strings.NewReader("2\n"), &bytes.Buffer{}, false)
	if got, err := askLang(map[string]string{}, p); err != nil || got != "python" {
		t.Errorf("line 2: %q, %v; want python", got, err)
	}
	// A flag answers the question: the input is never read.
	p = newPrompter(strings.NewReader(""), &bytes.Buffer{}, true)
	for flag, want := range map[string]string{"python": "python", "py": "python", "go": "go", "golang": "go", "GO": "go"} {
		if got, err := askLang(map[string]string{"lang": flag}, p); err != nil || got != want {
			t.Errorf("--lang=%s: %q, %v; want %q", flag, got, err, want)
		}
	}
	// No terminal: the default, never a wait.
	if got, err := askLang(map[string]string{}, nil); err != nil || got != "go" {
		t.Errorf("no terminal: %q, %v; want go", got, err)
	}
	if _, err := askLang(map[string]string{"lang": "ruby"}, nil); err == nil || !strings.Contains(err.Error(), "one of go, python") {
		t.Errorf("--lang=ruby: %v", err)
	}
}

// The plan after the last question: what the answers make, and the flags
// that say the same.
func TestPlanFlagLine(t *testing.T) {
	s := &scaffold{Dir: "shop", Module: "shop", UI: "live", DB: "sqlite", Mail: true, Auth: true, Frontend: "none"}
	want := "vuka new shop --lang=go --ui=live --db=sqlite --mail=yes --auth=yes --frontend=none --islands=no"
	if got := s.flagLine(); got != want {
		t.Errorf("flagLine = %q, want %q", got, want)
	}
	s.Module = "example.com/shop"
	if got := s.flagLine(); !strings.Contains(got, "vuka new shop example.com/shop --lang=go") {
		t.Errorf("flagLine with a module path = %q", got)
	}
	py := &pyScaffold{Dir: "shop", Islands: true}
	if got, want := py.flagLine(), "vuka new shop --lang=python --db=none --auth=no --islands=yes"; got != want {
		t.Errorf("python flagLine = %q, want %q", got, want)
	}
	var out bytes.Buffer
	p := newPrompter(strings.NewReader(""), &out, false)
	p.plan(s.what(), s.flagLine())
	if o := out.String(); !strings.Contains(o, "live pages, SQLite, sign-in, mail") || !strings.Contains(o, "--frontend=none") {
		t.Errorf("plan:\n%s", o)
	}
}

// Answered end to end with scripted keys: Language, then only that
// language's questions.
func TestAnswerLanguageFirst(t *testing.T) {
	// Python taken at the Language question: its three questions follow.
	p := newPrompter(strings.NewReader("\x1b[B\r"+"\x1b[B\r"+"\x1b[B\r"+"\r"), &bytes.Buffer{}, true)
	lang, err := askLang(map[string]string{}, p)
	if err != nil || lang != "python" {
		t.Fatalf("lang = %q, %v", lang, err)
	}
	s := &pyScaffold{}
	if err := s.answer(map[string]string{}, p); err != nil {
		t.Fatal(err)
	}
	if s.DB != "sqlite" || !s.Auth || s.Islands {
		t.Errorf("answers: %+v", s)
	}
}
