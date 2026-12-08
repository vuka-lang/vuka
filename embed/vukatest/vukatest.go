// Package vukatest tests the pages of a host app that embeds vuka: the
// whole of full vuka's viewtest, against any http.Handler serving them.
//
// Open drives a page over HTTP and its live connection, with Fill, Check,
// Select, Submit, Click, Navigate and the retrying Expect…; Browse does the
// same in headless Chrome (JS commands, islands, focus, real clicks); Mount
// drives a page's struct form. They are viewtest's, so a test of an embedded
// page reads as a test of a full vuka page:
//
//	h := app.Page(&Counter{}, vuka.Route("/counter"))
//	mux := http.NewServeMux()
//	mux.Handle("/_vuka/", app.Runtime())
//	mux.Handle("/counter", h)
//	p := vukatest.Open(t, mux, "/counter")
//	p.Click("Add")
//	p.Expect("#total").Text("1")
//
// A host framework's router is the handler, so its middleware, session and
// routes are the ones under test: see embed/laravel/vukatest.
package vukatest

import (
	"net/http"
	"testing"

	"github.com/vuka-lang/web/v2/viewtest"
)

// Live is an open page: viewtest's.
type Live = viewtest.Live

// Browser is a page open in headless Chrome: viewtest's.
type Browser = viewtest.Browser

// Page is a page's struct form: viewtest's.
type Page[T any] = viewtest.Page[T]

// Option configures Browse and Mount.
type Option = viewtest.Option

// Plain drives a form as a browser without script does.
func Plain() Option { return viewtest.Plain() }

// EventStream runs Browse's page with no WebSocket, over the event stream.
func EventStream() Option { return viewtest.EventStream() }

// Open serves h and opens the page at path as a new visitor, joining its
// live connection when it has one. The server and the connection close as
// the test ends.
func Open(t testing.TB, h http.Handler, path string) *Live {
	t.Helper()
	return viewtest.OpenHandler(t, h, path)
}

// Browse serves h and opens the page at path in headless Chrome. It skips
// the test where there is no Chrome (VUKA_CHROME names one).
func Browse(t testing.TB, h http.Handler, path string, opts ...Option) *Browser {
	t.Helper()
	return viewtest.BrowseHandler(t, h, path, opts...)
}

// Mount opens the page at path, a live page of type T whose struct form
// the test drives.
func Mount[T any](t testing.TB, h http.Handler, path string, opts ...Option) *Page[T] {
	t.Helper()
	return viewtest.MountHandler[T](t, h, path, opts...)
}
