package format

import (
	"bytes"
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// HostFormatter formats the code of a host page's block in its language:
// lang is the block's lang attribute, lowercased, and code the block's
// lines dedented as the SDK compiles them. It reports false to leave the
// block as written: no formatter for the language, or code it can't read.
type HostFormatter func(lang, code string) (string, bool)

// hostTools are the formatters tried for a host language, first found on
// PATH first: each reads the code on stdin and writes it formatted. A
// language without an entry (php) keeps its block as written.
var hostTools = map[string][][]string{
	"python": {{"ruff", "format", "-"}, {"black", "-q", "-"}},
}

// hostToolTimeout bounds one formatter run.
const hostToolTimeout = 10 * time.Second

// ExternalHost is the HostFormatter running the language's own formatter
// found on PATH (python: ruff format, else black) in dir, so it reads the
// project's configuration (pyproject.toml, ruff.toml). A language with no
// formatter installed keeps its block, silently.
func ExternalHost(dir string) HostFormatter {
	return func(lang, code string) (string, bool) {
		for _, tool := range hostTools[lang] {
			bin, err := exec.LookPath(tool[0])
			if err != nil {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), hostToolTimeout)
			cmd := exec.CommandContext(ctx, bin, tool[1:]...)
			cmd.Dir = dir
			cmd.Stdin = strings.NewReader(code)
			var out bytes.Buffer
			cmd.Stdout = &out
			err = cmd.Run()
			cancel()
			if err != nil {
				return "", false // code the formatter can't read: as written
			}
			return out.String(), true
		}
		return "", false
	}
}

var closeScript = regexp.MustCompile(`(?i)</script\s*>`)

// hostFormatted is text, a formatted host page, with its block's code
// formatted by f: the code from the line after the opening tag, indented
// by the block's common indentation, and </script> on its own line,
// indented as it was. Any other text, and a block f leaves, is returned
// as it is.
func hostFormatted(text string, f HostFormatter) string {
	m := leadScriptTag.FindStringSubmatchIndex(text)
	if m == nil {
		return text
	}
	l := scriptLang.FindStringSubmatch(text[m[2]:m[3]])
	if l == nil || !hostPage([]byte(text)) {
		return text
	}
	lang := strings.ToLower(l[1] + l[2] + l[3])
	start := m[1]
	c := closeScript.FindStringIndex(text[start:])
	if c == nil {
		return text
	}
	end := start + c[0]
	body := text[start:end]
	code, prefix := dedent(body)
	if code == "" {
		return text
	}
	out, ok := f(lang, code)
	if !ok {
		return text
	}
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, l := range lines {
		if l = strings.TrimRight(l, " \t"); l != "" {
			b.WriteString(prefix + l)
		}
		b.WriteString("\n")
	}
	if i := strings.LastIndexByte(body, '\n'); i >= 0 && strings.TrimLeft(body[i+1:], " \t") == "" {
		b.WriteString(body[i+1:])
	}
	return text[:start] + b.String() + text[end:]
}

// dedent is body's lines with their common leading whitespace removed, as
// Python's textwrap.dedent does, the empty lines around them dropped; and
// that whitespace.
func dedent(body string) (string, string) {
	lines := strings.Split(body, "\n")
	prefix, set := "", false
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ws := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
		if !set {
			prefix, set = ws, true
			continue
		}
		n := 0
		for n < len(prefix) && n < len(ws) && prefix[n] == ws[n] {
			n++
		}
		prefix = prefix[:n]
	}
	var b strings.Builder
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(strings.TrimPrefix(l, prefix) + "\n")
	}
	code := strings.Trim(b.String(), "\n")
	if code == "" {
		return "", prefix
	}
	return code + "\n", prefix
}
