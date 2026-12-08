package vukatest

import (
	"net/http"
	"testing"

	embedtest "github.com/vuka-lang/vuka/embed/v2/vukatest"
)

// Open, Browse and Mount are embed/vukatest's over the app itself: a
// *laravel.App (laravel.New) is the http.Handler, so the page is driven over
// a real server and its WebSocket, as a browser does, where Visit drives it
// through laraveltest's requests. Reach for Visit to test the app's
// middleware, session and policies request by request; for Open when the
// page's live behaviour is the test: events, patches, navigation, forms.
//
//	app, _ := laravel.New(options)
//	p := vukatest.Open(t, app, "/counter")
//	p.Click("+1")
//	p.Expect("#total").Text("1")
func Open(t testing.TB, h http.Handler, path string) *Live {
	t.Helper()
	return embedtest.Open(t, h, path)
}

// Browse is Open in headless Chrome.
func Browse(t testing.TB, h http.Handler, path string, opts ...embedtest.Option) *Browser {
	t.Helper()
	return embedtest.Browse(t, h, path, opts...)
}

// Mount drives a live page's struct form; the page is a StructPage[T].
func Mount[T any](t testing.TB, h http.Handler, path string, opts ...embedtest.Option) *StructPage[T] {
	t.Helper()
	return embedtest.Mount[T](t, h, path, opts...)
}

// Live is a page open over a real connection: embed/vukatest's.
type Live = embedtest.Live

// Browser is a page open in headless Chrome: embed/vukatest's.
type Browser = embedtest.Browser

// StructPage is a page's struct form: embed/vukatest's Page.
type StructPage[T any] = embedtest.Page[T]
