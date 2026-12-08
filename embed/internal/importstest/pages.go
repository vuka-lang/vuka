// Package importstest holds a page whose markup calls imported packages.
package importstest

import (
	"context"
	"time"

	"github.com/vuka-lang/vuka/embed/v2"
)

// Counter is the page.
type Counter struct {
	vuka.Component
	Title string
	Fee   int64
	Names []string
	When  time.Time
}

func (c *Counter) Mount(ctx context.Context) error {
	c.Title, c.Fee = "paid", 12345
	c.Names = []string{"ada", "grace"}
	c.When = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	return nil
}
