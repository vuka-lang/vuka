package vukalaravel

import (
	"bytes"
	"context"
	"html"
	"html/template"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/vuka-lang/vuka/embed/v2"
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

// Document is a vuka page's render taken apart, so the app's own document
// can hold it: the head tags the page's layouts add, the page's markup, and
// the script that starts its live runtime.
type Document struct {
	// Page is the page struct's name.
	Page string
	// Title is the title the page's markup or route sets; empty when it has
	// none and the document is titled with the app's name.
	Title string
	// Head holds the engine's head tags beyond the charset, viewport and
	// title: the kit's stylesheet, layouts/head.vuka.html.
	Head template.HTML
	// Body is the page's markup, without the runtime's script.
	Body template.HTML
	// Runtime is the live runtime's script.
	Runtime Runtime
	// Header is the engine's response headers, its cookies among them.
	Header http.Header
}

// Runtime is the script that starts a page's live runtime: its address,
// and its attributes (data-vk-token, data-vk-build-id, …).
type Runtime struct {
	Src   string
	Attrs map[string]string
}

// Token is the page's join token, empty for a page with no live parts.
func (r Runtime) Token() string { return r.Attrs["data-vk-token"] }

// Tag is the script as an element, as the engine writes it.
func (r Runtime) Tag() template.HTML {
	if r.Src == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<script src="` + html.EscapeString(r.Src) + `"`)
	for _, k := range sortedAttrs(r.Attrs) {
		b.WriteString(" " + k)
		if v := r.Attrs[k]; v != "" {
			b.WriteString(`="` + html.EscapeString(v) + `"`)
		}
	}
	b.WriteString(" defer></script>")
	return template.HTML(b.String())
}

// Presenter answers a vuka page's request with a response of its own kind
// instead of the app's root view: the Inertia package's answers an Inertia
// visit with a page object and a full load with Inertia's own root view.
type Presenter interface {
	Present(r *web.Request, d Document) (*web.Response, error)
}

// Root is the data of the root view (Config.RootView) a vuka page renders
// in. Its fields are Inertia's root view data, so one view serves both
// kinds of page: {{.Head}} in the head, {{.Body}} in the body.
type Root struct {
	// Component is the vuka page's name.
	Component string
	// Props is empty: a vuka page has no Inertia props.
	Props map[string]any
	// URL is the page's URL.
	URL string
	// Version is empty.
	Version string
	// Head is the document's head tags: the title and metadata the page and
	// the app's head configuration make, then the engine's.
	Head template.HTML
	// Body is the page's markup and the script of its live runtime.
	Body template.HTML
	// SSR is false.
	SSR bool
	// Data holds nothing.
	Data map[string]any
}

var (
	headRe     = regexp.MustCompile(`(?s)<head[^>]*>(.*?)</head>`)
	bodyRe     = regexp.MustCompile(`(?s)<body[^>]*>(.*)</body>`)
	charsetRe  = regexp.MustCompile(`<meta charset="[^"]*">`)
	viewportRe = regexp.MustCompile(`<meta name="viewport"[^>]*>`)
	titleRe    = regexp.MustCompile(`(?s)<title>(.*?)</title>`)
	runtimeRe  = regexp.MustCompile(`<script src="([^"]*/live\.js[^"]*)"([^>]*)></script>`)
	attrRe     = regexp.MustCompile(`([\w-]+)(?:="([^"]*)")?`)
)

// parseDocument takes the engine's reply apart. ok is false for a reply
// that isn't a page document.
func parseDocument(raw []byte, appName string) (d Document, ok bool) {
	s := string(raw)
	hm, bm := headRe.FindStringSubmatch(s), bodyRe.FindStringSubmatch(s)
	if hm == nil || bm == nil {
		return d, false
	}
	head := charsetRe.ReplaceAllString(hm[1], "")
	head = viewportRe.ReplaceAllString(head, "")
	if t := titleRe.FindStringSubmatch(head); t != nil {
		if title := html.UnescapeString(t[1]); title != appName {
			d.Title = title
		}
		head = strings.Replace(head, t[0], "", 1)
	}
	d.Head = template.HTML(strings.TrimSpace(head))
	body := bm[1]
	if i := strings.LastIndex(body, "<script src="); i >= 0 {
		if m := runtimeRe.FindStringSubmatchIndex(body[i:]); m != nil && m[0] == 0 {
			d.Runtime = Runtime{Src: html.UnescapeString(body[i+m[2] : i+m[3]]), Attrs: map[string]string{}}
			for _, a := range attrRe.FindAllStringSubmatch(body[i+m[4]:i+m[5]], -1) {
				if a[1] != "defer" {
					d.Runtime.Attrs[a[1]] = html.UnescapeString(a[2])
				}
			}
			body = body[:i] + body[i+m[1]:]
		}
	}
	d.Body = template.HTML(body)
	return d, true
}

func sortedAttrs(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// recorder is the response writer the engine writes a page to.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *recorder) Header() http.Header { return w.header }
func (w *recorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *recorder) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(p)
}
func (w *recorder) Flush() {}

// pageState is what the engine's hooks tell the handler that runs it.
type pageState struct{ headed bool }

type pageStateKey struct{}

// onMount reads a mounted page's Head method: the metadata the page
// declares merges into the request's head as the page mounts.
func onMount(ctx context.Context, page any) {
	h, ok := page.(interface{ Head() head.Head })
	if !ok {
		return
	}
	defer func() { recover() }() // a mount outside a request Laravel handled has no head to merge into
	head.Merge(ctx, h.Head())
	if st, ok := ctx.Value(pageStateKey{}).(*pageState); ok {
		st.headed = true
	}
}

// presenter is what answers the page's request: Config.Presenter, else the
// Inertia one for a request that went through inertia.Middleware, else
// nothing, and the page renders in the root view.
func (p *Package[U]) presenter(r *web.Request) Presenter {
	switch {
	case p.cfg.Presenter != nil:
		return p.cfg.Presenter
	case !p.cfg.NoInertia && hasInertia(r):
		return InertiaPresenter{}
	}
	return nil
}

// shared is the function that computes ctx.shared: Config.Shared, else
// the Share function of the app's inertia.Middleware, read for a request
// that went through it; nil when neither can apply.
func (p *Package[U]) shared() func(r *web.Request) (map[string]any, error) {
	switch {
	case p.cfg.Shared != nil:
		return p.cfg.Shared
	case p.cfg.NoInertia:
		return nil
	}
	return func(r *web.Request) (map[string]any, error) {
		m := p.middleware.Load()
		if m == nil || !hasInertia(r) {
			return nil, nil
		}
		for _, mw := range slices.Concat(m.Global, m.Web, m.API) {
			var share func(*web.Request) (inertia.Props, error)
			switch v := mw.(type) {
			case inertia.Middleware:
				share = v.Share
			case *inertia.Middleware:
				share = v.Share
			}
			if share != nil {
				return InertiaShared(share)(r)
			}
		}
		return nil, nil
	}
}

// Handler is the page's handler for the app's router as a framework
// handler: the page renders inside the app's root view with the head,
// assets and CSRF token the app's views have, or through Config.Presenter.
//
//	route.Get("/orders/{id}", pkg.Handler(&pages.Orders{}, embed.Route("/orders/{id}")))
//
// The page sets its title and metadata with a Head() head.Head method or
// head.Merge in Mount. A request that went through inertia.Middleware gets
// the page as an Inertia page (see Config.Presenter); an Inertia visit to
// an app without it is answered with a full-load location, never HTML.
func (p *Package[U]) Handler(proto any, opts ...embed.PageOption) web.Handler {
	h := p.page(proto, opts...)
	name := reflect.TypeOf(proto).Elem().Name()
	return func(r *web.Request) *web.Response {
		return p.serve(r, h, name)
	}
}

// engineRequest is a request the runtime made for itself: its in-place
// navigation, a page's deferred parts, a prefetch. The engine answers it
// with its own document. An Inertia prefetch is Inertia's.
func engineRequest(r *http.Request) bool {
	if r.Header.Get("Vk-Navigate") != "" || r.Header.Get("Vk-Parts") != "" {
		return true
	}
	return r.Header.Get("Purpose") == "prefetch" && r.Header.Get("X-Inertia") == ""
}

// raw is the engine's reply as it is.
func raw(rec *recorder) *web.Response {
	res := &web.Response{Status: rec.status, Header: http.Header{}, Body: rec.body.Bytes()}
	copyHeader(res.Header, rec.header)
	return res
}

func copyHeader(dst, src http.Header) {
	for k, v := range src {
		switch k {
		case "Content-Length", "Content-Encoding", "Content-Type":
			continue
		}
		dst[k] = v
	}
}

// serve is Handler's: the page in the app's document.
func (p *Package[U]) serve(r *web.Request, h http.Handler, name string) *web.Response {
	rec, doc, ok := p.render(r, h, name)
	if !ok {
		return raw(rec)
	}
	if pr := p.presenter(r); pr != nil {
		res, err := pr.Present(r, doc)
		if err != nil {
			return web.Fail(err)
		}
		copyHeader(res.Header, doc.Header)
		return res
	}
	status, header, body, err := p.plain(r, doc)
	if err != nil {
		return web.Fail(err)
	}
	res := &web.Response{Status: status, Header: header, Body: body}
	copyHeader(res.Header, doc.Header)
	return res
}

// render serves the page through the engine and takes its reply apart; ok
// is false for a reply the app's document doesn't hold (a redirect, an
// error page, what the runtime asked for itself).
func (p *Package[U]) render(r *web.Request, h http.Handler, name string) (rec *recorder, doc Document, ok bool) {
	st := &pageState{}
	rec = &recorder{header: http.Header{}}
	req := r.Request.WithContext(context.WithValue(r.Context(), pageStateKey{}, st))
	// the engine would compress a reply this parses and writes again
	req.Header = req.Header.Clone()
	req.Header.Del("Accept-Encoding")
	h.ServeHTTP(rec, req)
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	if engineRequest(r.Request) || rec.status != http.StatusOK || !strings.HasPrefix(rec.header.Get("Content-Type"), "text/html") {
		return rec, doc, false
	}
	doc, ok = parseDocument(rec.body.Bytes(), p.appName)
	if !ok {
		return rec, doc, false
	}
	doc.Page, doc.Header = name, rec.header
	if doc.Title != "" && !st.headed {
		head.Merge(r, head.Head{Title: doc.Title})
	}
	return rec, doc, true
}

// plain is the reply of an app without a Presenter: the page in the root
// view, or for an Inertia visit, the location to load in full.
func (p *Package[U]) plain(r *web.Request, d Document) (status int, header http.Header, body []byte, err error) {
	header = http.Header{"Content-Type": {"text/html; charset=utf-8"}}
	if r.Header.Get("X-Inertia") != "" {
		header.Set("X-Inertia-Location", r.FullURL())
		return http.StatusConflict, header, nil, nil
	}
	tags, err := head.Render(r)
	if err != nil {
		return 0, nil, nil, err
	}
	name := p.cfg.RootView
	if name == "" {
		name = "app"
	}
	body, err = view.Render(r, name, Root{
		Component: d.Page,
		Props:     map[string]any{},
		URL:       r.URL.RequestURI(),
		Head:      template.HTML(strings.TrimSpace(tags + "\n" + string(d.Head))),
		Body:      template.HTML(`<div id="`+pageElement+`">`) + d.Body + `</div>` + p.inElement(r, d.Runtime).Tag(),
		Data:      map[string]any{},
	})
	return http.StatusOK, header, body, err
}

// pageElement is the id of the element that wraps a page's markup in the
// root view: the live runtime patches it and nothing around it.
const pageElement = "vuka-page"

// titleSentinel stands for a page's title where the app's title format is
// read off what the head renders.
const titleSentinel = "vukapagetitle"

// inElement is the runtime's script told to keep to the page's element in
// the root view, and to title the document in the app's format as the page
// moves to another.
func (p *Package[U]) inElement(r *web.Request, rt Runtime) Runtime {
	if rt.Src == "" {
		return rt
	}
	attrs := make(map[string]string, len(rt.Attrs)+3)
	for k, v := range rt.Attrs {
		attrs[k] = v
	}
	attrs["data-vk-in"] = pageElement
	attrs["data-vk-app"] = p.appName
	if tags, err := head.Render(r, head.Head{Title: titleSentinel}); err == nil {
		if m := titleRe.FindStringSubmatch(tags); m != nil {
			if f := html.UnescapeString(m[1]); strings.Count(f, titleSentinel) == 1 {
				attrs["data-vk-title"] = strings.Replace(f, titleSentinel, "%s", 1)
			}
		}
	}
	rt.Attrs = attrs
	return rt
}

// capture keeps the framework's request on the request's context for a
// package with its own engine session, whose plant middleware isn't
// installed: where the standard handler Page returns can find it to render
// the page in the root view.
type capture struct{}

func (capture) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(context.WithValue(r.Context(), requestKey{}, r)))
}

// inRootView wraps a Page handler: with the framework's request on the
// context it renders the page into the root view, else the engine's own
// document is the reply.
func (p *Package[U]) inRootView(h http.Handler, name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		r, ok := hr.Context().Value(requestKey{}).(*web.Request)
		if !ok {
			h.ServeHTTP(w, hr)
			return
		}
		r = r.WithHTTP(hr)
		rec, doc, ok := p.render(r, h, name)
		if !ok {
			writeReply(w, rec.status, rec.header, rec.body.Bytes())
			return
		}
		status, header, body, err := p.plain(r, doc)
		if err != nil {
			r.Report(err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		copyHeader(header, doc.Header)
		writeReply(w, status, header, body)
	})
}

func writeReply(w http.ResponseWriter, status int, header http.Header, body []byte) {
	for k, v := range header {
		w.Header()[k] = v
	}
	w.WriteHeader(status)
	w.Write(body)
}
