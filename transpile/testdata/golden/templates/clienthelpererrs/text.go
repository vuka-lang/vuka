package main

import (
	"strings"

	ui "vukatest.local/stateui"
)

// Stars loops: its twin is by hand or not at all.
func Stars(n int) string {
	out := ""
	for range n {
		out += "*"
	}
	return out
}

// Size switches.
func Size(n int) string {
	switch {
	case n > 10:
		return "big"
	}
	return "small"
}

// Abs assigns its parameter again.
func Abs(n int) int {
	if n < 0 {
		n = -n
	}
	return n
}

// Count calls itself.
func Count(n int) int {
	if n <= 0 {
		return 0
	}
	return 1 + Count(n-1)
}

// Head slices a string's bytes.
func Head(s string) string {
	if len(s) > 3 {
		return s[:3]
	}
	return s
}

// Shout calls a function that isn't a helper.
func Shout(s string) string { return strings.ToUpper(s) + "!" }

var (
	_ = ui.RegisterHelper(Stars)
	_ = ui.RegisterHelper(Size)
	_ = ui.RegisterHelper(Abs)
	_ = ui.RegisterHelper(Count)
	_ = ui.RegisterHelper(Head)
	_ = ui.RegisterHelper(Shout)
)
