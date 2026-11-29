package components

import "github.com/vuka-lang/ui/v2/uigen"

// BoardWith is the coherence test's: a board with its states as given.
func BoardWith(b Board, open bool, floor int) *Board {
	b.open, b.floor = uigen.UseState(open), uigen.UseState(floor)
	return &b
}
