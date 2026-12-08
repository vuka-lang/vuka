package main

import (
	"sync"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// Two builds of one module at once (the editor's build and a rename's plan
// both stub the route trees) share the table of stubs: its writes, resets
// and reads are serialised, where they once crashed with "concurrent map
// writes". Run with -race.
func TestRouteStubsConcurrentBuilds(t *testing.T) {
	app := queryModule(t, map[string]string{
		"pages/ajira/index.vuka.html": "package ajira\n\nimport \"github.com/vuka-lang/ui/v2\"\n\ntype Index struct{ ui.Live }\n<p>home</p>\n",
		"pages/shop/index.vuka.html":  "package shop\n\nimport \"github.com/vuka-lang/ui/v2\"\n\ntype Index struct{ ui.Live }\n<p>shop</p>\n",
	})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 2 {
				routes := scanRoutes(app, "example.com/app", nil)
				pkgs, err := load.Discover(app, "example.com/app", app, true, nil)
				if err != nil {
					t.Error(err)
					return
				}
				pkgs, err = routes.stub(pkgs)
				if err != nil {
					t.Error(err)
					return
				}
				for _, p := range pkgs {
					routeStubsOf(p.Dir)
					stubbed(load.Generated{Target: p.Dir + "/x.go"})
				}
			}
		}()
	}
	wg.Wait()
}
