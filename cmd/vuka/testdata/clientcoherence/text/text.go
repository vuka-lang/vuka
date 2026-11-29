// Package text holds a helper client components of another package call.
package text

import "github.com/vuka-lang/ui/v2"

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
