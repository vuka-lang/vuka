package vukalaravel

import (
	"cmp"
	"context"
	"html"
	"regexp"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// InertiaPresenter renders vuka pages as Inertia pages: set as
// Config.Presenter, or used by the package on its own for a request that
// went through inertia.Middleware (Config.NoInertia turns that off). An
// Inertia visit to a vuka page, from a link or router.visit, gets a page
// object of the component that ships with vuka:install
// (resources/js/pages/Vuka.vue), which puts the page's markup in the
// document and starts vuka's live runtime on it, so moving between Inertia
// and vuka pages never reloads the document, and Inertia's history, scroll,
// progress bar and head keep working.
//
// A full load of a vuka page paints before any script runs: the response
// holds the page's markup in Inertia's app element, inside the component's
// own container, and the head tags the page's layouts add. Inertia and Vue
// then take the markup over (hydrating it, the way Inertia does a page its
// SSR server rendered), the component starts the live runtime on it once,
// and an Inertia visit gets the props alone as ever. The page object of the
// full load leaves the markup out, as it's in the document once already; an
// Inertia visit, which paints nothing, carries it. The render is Go's, so it
// needs no Node SSR server and leaves the app's own (for its Vue pages)
// alone.
type InertiaPresenter struct {
	// Component is the Inertia component that shows a vuka page; "Vuka"
	// (resources/js/pages/Vuka.vue) when unset.
	Component string

	// Layout is for an app that wraps its vuka pages in a Vue layout (a
	// persistent one, or a default layout). The server can't render a Vue
	// layout, so the markup it paints is left for Vue to mount fresh,
	// rather than to hydrate: the page's content still paints first, and
	// the layout appears around it when Vue loads, with no hydration
	// mismatch. An app with its own createInertiaApp setup decides that
	// itself.
	Layout bool

	// NoServerRender leaves a full load as an empty app element, filled
	// by the component once the scripts have loaded.
	NoServerRender bool
}

// Present implements Presenter.
func (p InertiaPresenter) Present(r *web.Request, d Document) (*web.Response, error) {
	component := cmp.Or(p.Component, "Vuka")
	props := InertiaProps(d)
	if p.NoServerRender || r.Header.Get("X-Inertia") != "" {
		return inertia.Render(component, props), nil
	}
	// The markup is Go's: Inertia's SSR server isn't asked about it, and
	// the page object doesn't carry a second copy of what the app element
	// holds. A layout makes Vue mount fresh, which needs the markup.
	inertia.WithoutSSR(r)
	if !p.Layout {
		delete(props, "html")
	}
	return inertia.Render(component, props).Then(func(r *web.Request, res *web.Response) error {
		res.Body = paint(res.Body, d, !p.Layout)
		return nil
	}), nil
}

var dataPage = regexp.MustCompile(`<script data-page="([^"]*)" type="application/json">`)

// paint puts a vuka page into Inertia's root view as the response of a
// full load: the page's head tags and the runtime's preload in the head,
// and the component's container, markup inside it, in the app element.
// The container is what Vuka.vue renders, so Vue's hydration finds what
// it expects; hydrate says whether Inertia's client is told to hydrate it.
func paint(root []byte, d Document, hydrate bool) []byte {
	doc := string(root)
	found := dataPage.FindStringSubmatch(doc)
	if found == nil {
		return root
	}
	empty := `<div id="` + found[1] + `"></div>`
	if !strings.Contains(doc, empty) {
		return root
	}
	filled := `<div id="` + found[1] + `">`
	if hydrate {
		filled = `<div data-server-rendered="true" id="` + found[1] + `">`
	}
	filled += `<div data-vuka-page="` + html.EscapeString(d.Page) + `">` + string(d.Body) + `</div></div>`
	doc = strings.Replace(doc, empty, filled, 1)

	tags := string(d.Head)
	if d.Runtime.Src != "" {
		tags += `<link rel="preload" as="script" href="` + html.EscapeString(d.Runtime.Src) + `">`
	}
	if i := strings.Index(doc, "</head>"); i >= 0 && tags != "" {
		doc = doc[:i] + tags + "\n" + doc[i:]
	}
	return []byte(doc)
}

// InertiaProps are the props of the component that shows the page: its
// markup, the page's name, the live runtime's script (the join token apart
// from it) and the head tags the page's layouts add. The head metadata the
// page sets is Inertia's own head prop.
func InertiaProps(d Document) inertia.Props {
	return inertia.Props{
		"html":    string(d.Body),
		"page":    d.Page,
		"token":   d.Runtime.Token(),
		"runtime": runtimeProp(d.Runtime),
		"assets":  string(d.Head),
	}
}

func runtimeProp(r Runtime) map[string]any {
	attrs := map[string]string{}
	for k, v := range r.Attrs {
		if k != "data-vk-token" {
			attrs[k] = v
		}
	}
	return map[string]any{"src": r.Src, "attrs": attrs}
}

// InertiaShared makes the Share function an app gives inertia.Middleware
// the source of its vuka pages' shared data, read as {ctx.shared.name}. A
// request that went through inertia.Middleware gets it without this call
// (Config.Shared unset); this is for an app that sets Config.Shared itself.
//
// A prop that is a plain value reads as it is, and a lazy function
// (inertia.Func, or a func(context.Context) (any, error)) is called for
// its value. A prop wrapped by Inertia's own helpers (Defer, Optional,
// Merge, …) is for Inertia's client and isn't read.
func InertiaShared(share func(r *web.Request) (inertia.Props, error)) func(r *web.Request) (map[string]any, error) {
	return func(r *web.Request) (map[string]any, error) {
		props, err := share(r)
		if err != nil {
			return nil, err
		}
		out := make(map[string]any, len(props))
		for key, value := range props {
			switch v := value.(type) {
			case *inertia.Prop:
				continue
			case inertia.Func:
				if out[key], err = v(r); err != nil {
					return nil, err
				}
			case func(context.Context) (any, error):
				if out[key], err = v(r); err != nil {
					return nil, err
				}
			default:
				out[key] = value
			}
		}
		return out, nil
	}
}

// hasInertia reports whether r went through inertia.Middleware, which
// keeps its state on the request's context where only its own functions
// read it: the one that sets a root view value panics without it.
func hasInertia(r *web.Request) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	inertia.ViewData(r, "vuka", true)
	return true
}
