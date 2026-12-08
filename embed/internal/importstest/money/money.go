// Package money formats amounts for the imports tests.
package money

import (
	"fmt"
	"time"
)

// Amount is an amount in cents.
type Amount struct {
	Cents int64
	Cur   string
}

// New makes an amount.
func New(cents int64) Amount { return Amount{Cents: cents, Cur: "TZS"} }

// Format writes the amount in a currency.
func (a Amount) Format(cur string) string { return fmt.Sprintf("%s %d", cur, a.Cents/100) }

// NewPtr makes an amount to change.
func NewPtr(cents int64) *Amount { a := New(cents); return &a }

// Double doubles the amount: a method on a pointer.
func (a *Amount) Double() *Amount { a.Cents *= 2; return a }

// Rate is the default rate.
const Rate = 1.5

// Currency is the default currency.
var Currency = "TZS"

// Parse reads an amount.
func Parse(s string) (Amount, error) {
	var n int64
	if _, err := fmt.Sscan(s, &n); err != nil {
		return Amount{}, fmt.Errorf("%q isn't an amount", s)
	}
	return New(n), nil
}

// Days is a count of days.
type Days int

// Due is when a date falls.
func Due(from time.Time, d Days) time.Time { return from.AddDate(0, 0, int(d)) }

// Chan opens a channel: not data.
func Chan() chan int { return nil }
