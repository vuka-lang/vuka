package main

import ui "vukatest.local/stateui"

// Repeat loops, and no client component calls it yet.
func Repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

var _ = ui.RegisterHelper(Repeat)
