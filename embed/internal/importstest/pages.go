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

// Tone is a prop type with constants a tag's value is one of.
type Tone string

const (
	ToneNeutral Tone = "neutral"
	ToneDanger  Tone = "danger"
)

// Accent is a colour: a preset or any CSS colour.
//
//vuka:open
type Accent string

const AccentBrand Accent = "brand"

// Size is a prop type with integer constants.
type Size int

const (
	SizeSmall Size = 1
	SizeLarge Size = 3
)

// Pill is a component whose props are defined types.
type Pill struct {
	vuka.Component
	Tone   Tone `vuka:"default=ToneNeutral"`
	Accent Accent
	Size   Size
}
