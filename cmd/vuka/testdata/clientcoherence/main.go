// The coherence cases of client components: each component rendered with
// generated props and states, its program and the helpers' twins, as JSON
// for clientcoherence.js.
package main

import (
	"context"
	"encoding/json"
	"html"
	"math/rand/v2"
	"os"
	"regexp"

	"example.com/app/components"
	"github.com/vuka-lang/ui/v2"
)

var mounts = regexp.MustCompile(`data-vk-c="([^"]*)"`)

type comp struct {
	Name  string   `json:"name"`
	Cases []string `json:"cases"`
}

func main() {
	r := rand.New(rand.NewPCG(1, 2))
	names := []string{"", "Ann", "bo lee", "Zoë Ångström", `<a href="x">&amp;</a>`, "x y z", "日本 語"}
	name := func() string { return names[r.IntN(len(names))] }
	ints := []int{0, 1, -1, 2, 3, 7, 10, -15, 99, 100, 101, 1234, -9999, 123456789}
	num := func() int { return ints[r.IntN(len(ints))] }
	floats := []float64{0, 0.5, 1.5, 2.5, -2.25, 1.005, 1.0 / 3, 100000, 1234567, 0.0001, 0.00001, 3, -0.001, 123456789012}
	flt := func() float64 { return floats[r.IntN(len(floats))] }
	gen := map[string]func() ui.Node{
		"Totals": func() ui.Node {
			return components.TotalsWith(components.Totals{Total: num(), Name: name()}, r.IntN(2) == 0, num())
		},
		"Cart": func() ui.Node {
			items := make([]components.Item, 1+r.IntN(3))
			for i := range items {
				items[i] = components.Item{Name: name(), Price: num(), Qty: r.IntN(3)}
			}
			tags := map[string]int{"a": num()}
			if r.IntN(2) == 0 {
				tags["x"] = num()
			}
			qs := []string{"", "x", "a"}
			return components.CartWith(components.Cart{Items: items, Rate: append(floats, 1e21)[r.IntN(len(floats)+1)], Count: num(), Tags: tags, Owner: &components.Owner{Name: name(), VIP: r.IntN(2) == 0}}, qs[r.IntN(3)], r.IntN(len(items)))
		},
		"Shelf": func() ui.Node {
			items := make([]string, r.IntN(4))
			for i := range items {
				items[i] = name()
			}
			return components.ShelfWith(components.Shelf{Items: items, Name: name(), Size: num()}, r.IntN(2) == 0)
		},
		"Stats": func() ui.Node {
			return components.StatsWith(components.Stats{Mean: flt(), Scale: []float64{1, 2, 0.5, 3}[r.IntN(4)], Limit: num(), Label: name(), Active: r.IntN(2) == 0}, r.IntN(2) == 0)
		},
	}
	gen["Labels"] = func() ui.Node {
		return components.LabelsWith(components.Labels{Count: num(), Name: name(), Cents: num(), Score: append(floats, 50, 75, 89.99, 90, -0.05, 0.125, 0.375)[r.IntN(len(floats)+7)], By: []int{0, 1, -1, 3, 7, -15}[r.IntN(6)]}, r.IntN(2) == 0, num())
	}
	// orders a board shows: the first case's, then others taking some
	// away, adding some, reordering, or none
	pool := []components.Order{
		{ID: 1, Ref: "a-1", Cents: 1250, Tags: []string{"x"}},
		{ID: 2, Ref: "b<2>", Cents: 50, Late: true},
		{ID: 3, Ref: "javascript:alert(1)", Cents: 99999, Tags: []string{"y", "z"}},
		{ID: 4, Ref: "d&4", Cents: -500, Late: true, Tags: []string{"z"}},
		{ID: 5, Ref: "", Cents: 0},
	}
	boards := 0
	gen["Board"] = func() ui.Node {
		var os []components.Order
		switch boards++; {
		case boards == 1:
			os = pool[:3]
		case boards%5 == 0:
		default:
			for _, i := range r.Perm(len(pool))[:1+r.IntN(len(pool))] {
				o := pool[i]
				if r.IntN(3) == 0 {
					o.Tags = append([]string{"n"}, o.Tags...)
				}
				os = append(os, o)
			}
		}
		links := []string{"/orders/", "https://x.test/", ""}
		return components.BoardWith(components.Board{Orders: os, Title: name(), Link: links[r.IntN(3)]}, r.IntN(2) == 0, []int{0, 100, 5000}[r.IntN(3)])
	}
	// rows a rack holds: as for the board, some taken away, some added,
	// some moved, so the browser makes rows the first case hasn't
	slots := []components.Slot{{ID: 1, Name: "a", N: 1}, {ID: 2, Name: "b<2>", N: -3}, {ID: 7, Name: "Zoë", N: 10}, {ID: 9, Name: "", N: 0}}
	racks := 0
	gen["Rack"] = func() ui.Node {
		var ss []components.Slot
		switch racks++; {
		case racks == 1:
			ss = slots[:1]
		case racks%5 == 0:
		default:
			for _, i := range r.Perm(len(slots))[:1+r.IntN(len(slots))] {
				ss = append(ss, slots[i])
			}
		}
		return components.RackWith(components.Rack{Rows: ss, Title: name(), Open: r.IntN(2) == 0}, r.IntN(2) == 0)
	}
	var out struct {
		Helpers  string            `json:"helpers"`
		Programs map[string]string `json:"programs"` // each mount's, by its hash
		Comps    []comp            `json:"comps"`
	}
	out.Programs = map[string]string{}
	_, js := ui.ClientHelpers()
	out.Helpers = string(js)
	for _, n := range []string{"Totals", "Cart", "Stats", "Board", "Shelf", "Labels", "Rack"} {
		c := comp{Name: n}
		cases := 16
		if n == "Labels" {
			cases = 48
		}
		for range cases {
			h, err := ui.String(context.Background(), gen[n]())
			if err != nil {
				panic(err)
			}
			c.Cases = append(c.Cases, h)
			for _, mt := range mounts.FindAllStringSubmatch(h, -1) {
				var m struct{ C string }
				json.Unmarshal([]byte(html.UnescapeString(mt[1])), &m)
				src, _ := ui.ClientProgram(m.C)
				out.Programs[m.C] = string(src)
			}
		}
		out.Comps = append(out.Comps, c)
	}
	json.NewEncoder(os.Stdout).Encode(out)
}
