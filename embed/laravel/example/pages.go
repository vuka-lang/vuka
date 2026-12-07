package main

import (
	"context"
	"net/http"

	vukalaravel "github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/v2"
)

// Counter: fields are state, methods are events; the markup is
// resources/pages/counter.vuka.html.
type Counter struct {
	vuka.Component
	Count int
	Step  vuka.URL[int]
}

func (c *Counter) Mount(ctx context.Context) error {
	if c.Step.Get() == 0 {
		c.Step.V = 1
	}
	return nil
}

func (c *Counter) Add(ctx context.Context, n int) error {
	c.Count += n
	return nil
}

// Orders: ID binds from the route's {id}; Store arrives from the app's
// services, per call — no Provide, no wiring.
type Orders struct {
	vuka.Component
	ID    vuka.URL[int]
	Item  string
	Store *OrderStore
}

func (o *Orders) Mount(ctx context.Context) error {
	if o.Item == "" { // a Render with props may have set it
		o.Item = o.Store.Get(o.ID.Get())
	}
	if o.Item == "" {
		o.Item = "nothing here"
	}
	return nil
}

// featured renders a page with pre-set props from an ordinary handler.
func featured(pkg *vukalaravel.Package[User]) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pkg.Render(w, r, &Orders{ID: vuka.URL[int]{V: 7}})
	})
}
