package main

import (
	"context"

	"github.com/vuka-lang/vuka/embed/v2"
)

// Counter is the canonical live page: exported fields are state, exported
// methods are events, the markup is pages/counter.vuka.html (matched by
// the type's name).
type Counter struct {
	vuka.Component
	Count int
	Step  vuka.URL[int] // ?step= in the URL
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

// Orders shows one order; the id binds from the route's {id}, and the
// store is the app's own service, injected.
type Orders struct {
	vuka.Component
	ID   vuka.URL[int]
	Item string
}

func (o *Orders) Mount(ctx context.Context, store *OrderStore) error {
	if o.Item == "" { // Render-with-props may have set it already
		o.Item = store.Get(o.ID.Get())
	}
	if o.Item == "" {
		o.Item = "nothing here"
	}
	return nil
}
