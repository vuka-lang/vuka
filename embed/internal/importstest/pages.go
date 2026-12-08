// Package importstest holds a page whose markup calls imported packages.
package importstest

import (
	"context"
	"strings"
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

// Label is a computed method: markup calls it.
func (c *Counter) Label(prefix string) string { return prefix + c.Title }

// Feed returns a channel: not data.
func (c *Counter) Feed() chan int { return nil }

// Badge is a props-only component with a computed method.
type Badge struct {
	vuka.Component
	Text string
}

// Shout is the text, loud.
func (b *Badge) Shout(suffix string) string { return strings.ToUpper(b.Text) + suffix }
