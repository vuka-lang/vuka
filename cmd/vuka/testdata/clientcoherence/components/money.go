package components

import (
	"strconv"

	"github.com/vuka-lang/ui/v2"
)

// Money is cents as dollars: $12.05, -$0.50.
func Money(cents int) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	c := strconv.Itoa(cents % 100)
	if len(c) < 2 {
		c = "0" + c
	}
	return sign + "$" + strconv.Itoa(cents/100) + "." + c
}

var _ = ui.RegisterHelper(Money, `(c) => {
	const sign = c < 0 ? "-" : "", a = Math.abs(c);
	return sign + "$" + Math.trunc(a / 100) + "." + String(a % 100).padStart(2, "0");
}`)
