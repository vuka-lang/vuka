package main

import (
	"strconv"

	ui "vukatest.local/stateui"
)

// Plural is a count and its noun.
func Plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// Truncate keeps a text's first n runes.
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Price is cents as dollars, calling helpers of its own.
func Price(cents int) string {
	if cents < 0 {
		return "-" + dollars(-cents)
	}
	return dollars(cents)
}

func dollars(c int) string {
	whole, frac := c/100, c%100
	return "$" + strconv.Itoa(whole) + "." + pad2(frac)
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
	}
	return "F"
}

// Percent is a ratio as a percentage, one decimal.
func Percent(x float64) string {
	return strconv.FormatFloat(x*100, 'f', 1, 64) + "%"
}

var (
	_ = ui.RegisterHelper(Plural)
	_ = ui.RegisterHelper(Truncate)
	_ = ui.RegisterHelper(Price)
	_ = ui.RegisterHelper(dollars)
	_ = ui.RegisterHelper(pad2)
	_ = ui.RegisterHelper(Grade)
	_ = ui.RegisterHelper(Percent)
	_ = ui.RegisterHelper(Initial, `(s) => s.slice(0, 1)`)
)

// Initial has its twin by hand.
func Initial(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}
