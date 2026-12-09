package vuka

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
)

// SharedLive is what a component embeds in place of Component to be
// rendered once for every page that shows it, as full vuka's ui.SharedLive:
// one instance per engine, mounted when the first page shows it or the
// first broadcast reaches it, whose frame goes to every viewer as one slice.
//
//	type PriceBoard struct {
//		vuka.SharedLive
//		prices []Price
//	}
//
//	func (b *PriceBoard) Info(ctx context.Context, m vuka.Message) error { … }
//
//	vuka.Broadcast[*PriceBoard](ctx, Price{"TZS", 2510})
//
// Its tag, <components.PriceBoard/>, takes no props or content: what every
// page shows can't hold anything of one viewer. So it has no exported
// fields, no events, no Update, no browser state and no forms, and its
// markup reads no ctx (each an error at the build). A change for everyone
// is a Broadcast, which its Info takes; per-viewer interaction is a
// per-page component that wraps it.
type SharedLive struct{ Component }

func (*SharedLive) sharedLive() {}

// SharedComponent is a pointer to a struct embedding SharedLive.
type SharedComponent interface{ sharedLive() }

var sharedType = reflect.TypeOf(SharedLive{})

func embedsShared(t reflect.Type) bool {
	for i := range t.NumField() {
		if f := t.Field(i); f.Anonymous && f.Type == sharedType {
			return true
		}
	}
	return false
}

// Broadcast delivers msg to the shared component T in every app that
// registers it: its one instance's Info, then one render and one frame for
// every page showing it. It works from anywhere: a request, an event, a
// job. A replica relays it to the others (vuka.Relay).
func Broadcast[T SharedComponent](ctx context.Context, msg any) error {
	typ := reflect.TypeFor[T]()
	apps := sharedApps.of(typ.Elem())
	if len(apps) == 0 {
		return fmt.Errorf("embed: Broadcast[%s]: no app registers it (vuka.Components)", typ)
	}
	var errs []error
	for _, a := range apps {
		errs = append(errs, a.broadcastShared(ctx, typ.Elem(), msg))
	}
	return errors.Join(errs...)
}

// broadcastShared sends msg to the app's shared component of type t.
func (a *App) broadcastShared(ctx context.Context, t reflect.Type, msg any) error {
	b, err := a.ready(ctx)
	if err != nil {
		return err
	}
	name, ok := b.shared[t]
	if !ok {
		return fmt.Errorf("embed: Broadcast[*%s]: the app has no markup for it under components/", t.Name())
	}
	return b.e.BroadcastShared(ctx, name, msg)
}

// sharedApps is which apps register each shared component's type.
var sharedApps = &appsByType{m: map[reflect.Type][]*App{}}

type appsByType struct {
	mu sync.Mutex
	m  map[reflect.Type][]*App
}

func (r *appsByType) add(t reflect.Type, a *App) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.m[t] {
		if x == a {
			return
		}
	}
	r.m[t] = append(r.m[t], a)
}

func (r *appsByType) drop(a *App) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for t, as := range r.m {
		out := as[:0]
		for _, x := range as {
			if x != a {
				out = append(out, x)
			}
		}
		if len(out) == 0 {
			delete(r.m, t)
		} else {
			r.m[t] = out
		}
	}
}

func (r *appsByType) of(t reflect.Type) []*App {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*App(nil), r.m[t]...)
}

// checkShared refuses what a shared component can't hold: anything a viewer
// would change.
func checkShared(s *pageSchema) error {
	bad := func(what string) error {
		return fmt.Errorf("embed: component %s is shared, rendered once for every page, so it %s: per-viewer values belong to a per-page component that wraps it", s.name, what)
	}
	for _, f := range s.fields {
		switch {
		case f.kind == kindPageEmbed || f.kind == kindDep || f.kind == kindServer:
		case f.isSignal():
			return bad("holds no browser state (" + f.name + ")")
		case f.exported(s):
			return bad("takes no props (" + f.name + ")")
		default:
			return bad("holds no " + f.name)
		}
	}
	if len(s.events) > 0 {
		return bad("answers no events (" + eventNames(s)[0] + "): a change for everyone is a vuka.Broadcast, which its Info takes")
	}
	if s.update != nil || s.onChange != nil {
		return bad("takes no props, so it has no Update or OnChange")
	}
	return nil
}
