package main

import (
	"strconv"

	ui "vukatest.local/stateui"
)

// Money is cents as dollars.
func Money(cents int) string { return "$" + strconv.Itoa(cents/100) }

var _ = ui.RegisterHelper(Money, `(c) => "$" + Math.trunc(c / 100)`)
