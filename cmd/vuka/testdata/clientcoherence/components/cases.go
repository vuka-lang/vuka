package components

import "github.com/vuka-lang/ui/v2/uigen"

// TotalsWith, CartWith and StatsWith are the coherence test's: a component
// with its states as given.
func TotalsWith(t Totals, open bool, extra int) *Totals {
	t.open, t.extra = uigen.UseState(open), uigen.UseState(extra)
	return &t
}

func CartWith(c Cart, q string, n int) *Cart {
	c.q, c.n = uigen.UseState(q), uigen.UseState(n)
	return &c
}

func StatsWith(s Stats, on bool) *Stats {
	s.on = uigen.UseState(on)
	return &s
}

func ShelfWith(s Shelf, on bool) *Shelf {
	s.on = uigen.UseState(on)
	return &s
}

func RackWith(r Rack, on bool) *Rack {
	r.on = uigen.UseState(on)
	return &r
}

func LabelsWith(l Labels, wide bool, n int) *Labels {
	l.wide, l.n = uigen.UseState(wide), uigen.UseState(n)
	return &l
}
