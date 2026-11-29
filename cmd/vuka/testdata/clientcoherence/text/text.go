// Package text holds a helper client components of another package call.
package text

import (
	"strconv"

	"github.com/vuka-lang/ui/v2"
)

// Initials is a name's first letters, up to two.
func Initials(name string, upper bool) string {
	out := ""
	start := true
	for _, r := range name {
		if r == ' ' {
			start = true
			continue
		}
		if start && len([]rune(out)) < 2 {
			s := string(r)
			if upper && r >= 'a' && r <= 'z' {
				s = string(r - 32)
			}
			out += s
		}
		start = false
	}
	return out
}

var _ = ui.RegisterHelper(Initials, `(name, upper) => {
	let out = [], start = true;
	for (const ch of name) {
		if (ch === " ") { start = true; continue; }
		if (start && out.length < 2) out.push(upper && ch >= "a" && ch <= "z" ? ch.toUpperCase() : ch);
		start = false;
	}
	return out.join("");
}`)

// Plural is a count and its noun; the twin is derived from the body.
func Plural(n int, word string) string {
	if n == 1 || n == -1 {
		return strconv.Itoa(n) + " " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// Truncate keeps a text's first n runes; the twin is derived.
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

var (
	_ = ui.RegisterHelper(Plural)
	_ = ui.RegisterHelper(Truncate)
)
