package vukalaravel

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/vuka-lang/vuka/embed/v2"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Routes is a router that knows vuka pages: the framework's own, with Get
// to route a page. The path is the framework's, groups' prefixes and
// all, so the page's parameters are the route's ({order}), a page's
// vuka.URL fields bind from them, and the route's name is the name
// route("orders.show", id) links by in markup.
//
//	vuka := pages.Vuka.Routes(route)
//	vuka.Get("/orders/{order}", &orders.Show{}).Name("orders.show").Middleware(auth.Authenticate{})
type Routes[U any] struct {
	pkg    *Package[U]
	router *routing.Router
}

// Routes wraps route, the router a routes file receives or any group of it.
func (p *Package[U]) Routes(route *routing.Router) *Routes[U] {
	return &Routes[U]{pkg: p, router: route}
}

// Router is the framework's router the wrapper routes on.
func (r *Routes[U]) Router() *routing.Router { return r.router }

// Prefix is the wrapper for routes under prefix, as routing.Router.Prefix.
func (r *Routes[U]) Prefix(prefix string) *Routes[U] { return r.with(r.router.Prefix(prefix)) }

// Name is the wrapper for routes whose names start with prefix.
func (r *Routes[U]) Name(prefix string) *Routes[U] { return r.with(r.router.Name(prefix)) }

// Middleware is the wrapper for routes behind middleware.
func (r *Routes[U]) Middleware(m ...web.Middleware) *Routes[U] {
	return r.with(r.router.Middleware(m...))
}

// Group runs register with a wrapper for the router's group.
func (r *Routes[U]) Group(register func(vuka *Routes[U])) {
	r.router.Group(func(route *routing.Router) { register(r.with(route)) })
}

func (r *Routes[U]) with(route *routing.Router) *Routes[U] {
	return &Routes[U]{pkg: r.pkg, router: route}
}

// Get routes a live page at path and returns the framework's route, named
// after the page's struct (Counter is "counter", IDEdit "id-edit") under the
// router's Name prefix; Name on the route replaces it, and two routes of one
// name are an error when the app checks its pages. The
// page's events are POSTs to the same path, so the route takes them too and
// they run its middleware: Name and Middleware chain on it, and it is listed by
// route:list. opts are the page's embed options.
func (r *Routes[U]) Get(path string, page any, opts ...vuka.PageOption) *routing.Route {
	return r.get(path, page, routeNameOf(page), opts...)
}

// get is Get with the route's default name: the struct's, or a Folder's
// path. Name on the returned route replaces it.
func (r *Routes[U]) get(path string, page any, routeName string, opts ...vuka.PageOption) *routing.Route {
	h := &pageHandler{presenting: func(req *web.Request) bool { return r.pkg.presenter(req) != nil }}
	route := r.router.Any(path, h.serve).Name(routeName)
	uri := uriOf(route)
	enginePath, fields, err := enginePath(uri)
	if err != nil {
		panic(fmt.Sprintf("vukalaravel: GET %s: %v", uri, err))
	}
	h.fields = fields
	pageOpts := append([]vuka.PageOption{
		vuka.Route(enginePath),
		vuka.RouteNameFunc(func() string { return nameOf(r.router, uri) }),
	}, opts...)
	engine := r.pkg.page(page, pageOpts...)
	name := reflect.TypeOf(page).Elem().Name()
	h.web = func(req *web.Request) *web.Response { return r.pkg.serve(req, engine, name) }
	h.next = web.WrapHandler(r.pkg.wrap(engine, name))
	r.pkg.routed(pageRoute{page: page, uri: uri, route: route, router: r.router})
	return route
}

// Folder routes a tree's page files (see vuka.Folder) under its prefix,
// each paired with the struct among protos its name finds, and returns
// the framework's routes: Name and Middleware chain on the wrapper as for
// Get. Explicit Get routes and a Folder mix; a page routed by hand is left
// out of protos.
//
//	vuka.Prefix("/ajira").Middleware(staff).Folder("users", &Index{}, &Edit{})
func (r *Routes[U]) Folder(tree string, protos ...any) ([]*routing.Route, error) {
	info, ok := r.pkg.App().TreeInfo(tree)
	if !ok {
		return nil, fmt.Errorf("vukalaravel: no tree %q: Tree adds it before Folder routes it", tree)
	}
	found, err := vuka.Folder(info.FS, protos...)
	if err != nil {
		return nil, fmt.Errorf("vukalaravel: tree %s: %w", tree, err)
	}
	group := r
	if info.Prefix != "" {
		group = r.Prefix(info.Prefix)
	}
	var routes []*routing.Route
	for _, f := range found {
		routes = append(routes, group.get(f.Route, f.Proto, f.Name, vuka.InTree(tree), vuka.File(f.File)))
	}
	return routes, nil
}

// pageRoute is a page the package routed: what a transport needs to
// attach routes of its own beside the page's.
type pageRoute struct {
	page   any
	uri    string
	route  *routing.Route
	router *routing.Router
}

func (p *Package[U]) routed(pr pageRoute) {
	p.mu.Lock()
	p.routes = append(p.routes, pr)
	p.mu.Unlock()
}

// pageHandler hands a request to the page's handler with the route's
// request in its context, for Request.
type pageHandler struct {
	next   web.Handler // the page as the engine serves it
	web    web.Handler // the page in the app's document, through a presenter
	fields map[string]string

	presenting func(r *web.Request) bool
}

type routedKey struct{}

type routed struct {
	r      *http.Request
	fields map[string]string
}

// serve is the page as a framework handler: through a presenter when the
// app has one or the request went through inertia.Middleware, as the
// engine serves it otherwise.
func (h *pageHandler) serve(r *web.Request) *web.Response {
	ctx := context.WithValue(r.Context(), routedKey{}, &routed{r: r.Request, fields: h.fields})
	r = r.WithContext(ctx)
	if h.presenting(r) {
		return h.web(r)
	}
	return h.next(r)
}

// Request is the route's request as model.FromRoute reads it, for a page's
// Mount on a page routed by Routes:
//
//	order, err := model.FromRoute[models.Order](vukalaravel.Request(ctx), "order")
//
// Its path values are the route's parameters. A context that isn't a
// routed page's load, a live socket's event for one, has none.
func Request(ctx context.Context) model.Request {
	rt, _ := ctx.Value(routedKey{}).(*routed)
	return &routedRequest{Context: ctx, routed: rt}
}

type routedRequest struct {
	context.Context
	routed *routed
}

func (r *routedRequest) PathValue(name string) string {
	if r.routed == nil {
		return ""
	}
	return r.routed.r.PathValue(name)
}

func (r *routedRequest) RouteField(name string) string {
	if r.routed == nil {
		return ""
	}
	return r.routed.fields[name]
}

// uriOf is the route's path: its String is "GET {domain}/path".
func uriOf(route *routing.Route) string {
	_, rest, _ := strings.Cut(route.String(), " ")
	if i := strings.Index(rest, "/"); i >= 0 {
		return rest[i:]
	}
	return "/"
}

// nameOf is the name the framework's router holds for the page's route.
func nameOf(router *routing.Router, uri string) string {
	for _, ri := range router.Routes() {
		if ri.URI == uri && (len(ri.Methods) == 0 || slices.Contains(ri.Methods, http.MethodGet)) {
			return ri.Name
		}
	}
	return ""
}

// enginePath is the route's path in the engine's syntax, with the columns
// its parameters bind by ({post:slug}) apart. An optional parameter has no
// page: register the page at each of its paths.
func enginePath(uri string) (path string, fields map[string]string, err error) {
	segs := strings.Split(uri, "/")
	for i, s := range segs {
		if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
			continue
		}
		name := s[1 : len(s)-1]
		if strings.HasSuffix(name, "?") {
			return "", nil, fmt.Errorf("the optional parameter %s: a page has one path, so register it at each", s)
		}
		wild := strings.HasSuffix(name, "...")
		name = strings.TrimSuffix(name, "...")
		if n, field, ok := strings.Cut(name, ":"); ok {
			if fields == nil {
				fields = map[string]string{}
			}
			name, fields[n] = n, field
		}
		segs[i] = "{" + name
		if wild {
			segs[i] += "..."
		}
		segs[i] += "}"
	}
	return strings.Join(segs, "/"), fields, nil
}

// external are the app's named routes that aren't vuka pages, in the
// engine's path syntax, for links by name from a page's markup: an
// Inertia page, a form's action, any route of the framework's. A route
// whose path the engine can't write (a parameter that isn't a name) is
// left out.
func (p *Package[U]) external() []vuka.ExternalRoute {
	paged := map[string]bool{}
	p.mu.Lock()
	for _, pr := range p.routes {
		paged[pr.uri] = true
	}
	p.mu.Unlock()
	var out []vuka.ExternalRoute
	for _, r := range p.appRoutes() {
		if r.Name == "" || paged[r.URI] {
			continue
		}
		path, _, err := enginePath(strings.NewReplacer("?}", "}", "...}", "}").Replace(r.URI))
		if err != nil || !linkable(path) {
			continue
		}
		out = append(out, vuka.ExternalRoute{Name: r.Name, Path: path})
	}
	return out
}

// linkable reports whether a path is literals and {name} segments, which
// is what the engine writes a link from.
func linkable(path string) bool {
	for _, seg := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if !strings.ContainsAny(seg, "{}") {
			continue
		}
		name, ok := strings.CutPrefix(seg, "{")
		name, ok2 := strings.CutSuffix(name, "}")
		if !ok || !ok2 || name == "" {
			return false
		}
		for _, c := range name {
			if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
				return false
			}
		}
	}
	return true
}

// routeNameOf is a page's default route name: its struct's name in
// kebab case.
func routeNameOf(page any) string {
	t := reflect.TypeOf(page)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil {
		return ""
	}
	return kebab(t.Name())
}

// kebab is a Go name as kebab-case words: UserProfile is user-profile and
// IDEdit id-edit.
func kebab(name string) string {
	rs := []rune(name)
	var b strings.Builder
	for i, r := range rs {
		if i > 0 && unicode.IsUpper(r) {
			prev := rs[i-1]
			next := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || unicode.IsUpper(prev) && next {
				b.WriteByte('-')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}
