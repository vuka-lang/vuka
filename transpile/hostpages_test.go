package transpile_test

import (
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
)

func TestHostPageKeys(t *testing.T) {
	for _, c := range []struct{ name, key, short string }{
		{"rooms/view", "roomsview", ""},
		{"order-row", "orderrow", ""},
		{"[id]/edit", "idedit", "edit"},
		{"orders/[order]/lines/[line]", "ordersorderlinesline", "orderslines"},
		{"[id]", "id", ""},
		{"RoomsView", "roomsview", ""},
	} {
		if got := transpile.HostPageKey(c.name); got != c.key {
			t.Errorf("HostPageKey(%q) = %q, want %q", c.name, got, c.key)
		}
		if got := transpile.HostPageShortKey(c.name); got != c.short {
			t.Errorf("HostPageShortKey(%q) = %q, want %q", c.name, got, c.short)
		}
	}
}
