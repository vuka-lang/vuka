package components

import (
	"strconv"

	"github.com/vuka-lang/ui/v2"
)

// The helpers Labels calls, their twins derived from these bodies: number
// formatting, a branchy one, Go's integer division and float formatting.

// Price is cents as dollars: $12.05, -$0.50.
func Price(cents int) string {
	if cents < 0 {
		return "-" + dollars(-cents)
	}
	return dollars(cents)
}

func dollars(c int) string {
	return "$" + strconv.Itoa(c/100) + "." + pad2(c%100)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// Grade is a score's letter.
func Grade(score float64) string {
	const pass = 50
	if score >= 90 {
		return "A"
	} else if score >= 75 {
		return "B"
	} else if score >= pass {
		return "C"
	} else if score < 0 {
		return "?"
	}
	return "F"
}

// Percent is a ratio as a percentage, one decimal, rounded half to even.
func Percent(x float64) string {
	return strconv.FormatFloat(x*100, 'f', 1, 64) + "%"
}

// Share is n's part of a total: Go's integer division and remainder.
func Share(total, n int) string {
	if n == 0 {
		return "-"
	}
	q, r := total/n, total%n
	return strconv.Itoa(q) + " r" + strconv.Itoa(r)
}

// Half is a float as the spot shows it, fmt's %v.
func Half(x float64) float64 {
	var h = x / 2
	return h
}

var (
	_ = ui.RegisterHelper(Price)
	_ = ui.RegisterHelper(dollars)
	_ = ui.RegisterHelper(pad2)
	_ = ui.RegisterHelper(Grade)
	_ = ui.RegisterHelper(Percent)
	_ = ui.RegisterHelper(Share)
	_ = ui.RegisterHelper(Half)
)
