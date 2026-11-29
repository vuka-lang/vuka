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

var mount = regexp.MustCompile(`data-vk-c="([^"]*)"`)

type comp struct {
	Name    string   `json:"name"`
	Program string   `json:"program"`
	Cases   []string `json:"cases"`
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
		"Stats": func() ui.Node {
			return components.StatsWith(components.Stats{Mean: flt(), Scale: []float64{1, 2, 0.5, 3}[r.IntN(4)], Limit: num(), Label: name(), Active: r.IntN(2) == 0}, r.IntN(2) == 0)
		},
	}
	var out struct {
		Helpers string `json:"helpers"`
		Comps   []comp `json:"comps"`
	}
	_, js := ui.ClientHelpers()
	out.Helpers = string(js)
	for _, n := range []string{"Totals", "Cart", "Stats"} {
		c := comp{Name: n}
		for range 16 {
			h, err := ui.String(context.Background(), gen[n]())
			if err != nil {
				panic(err)
			}
			c.Cases = append(c.Cases, h)
			if c.Program == "" {
				var m struct{ C string }
				json.Unmarshal([]byte(html.UnescapeString(mount.FindStringSubmatch(h)[1])), &m)
				src, _ := ui.ClientProgram(m.C)
				c.Program = string(src)
			}
		}
		out.Comps = append(out.Comps, c)
	}
	json.NewEncoder(os.Stdout).Encode(out)
}
