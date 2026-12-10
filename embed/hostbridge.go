package vuka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/web/v2/engine"
)

// bridge is the reflective host: the engine's calls answered by the
// registered page structs.
type bridge struct {
	app       *App
	schemas   map[string]*pageSchema
	stateless map[string]*pageSchema // the props-only components, by their markup's component name (computed methods)
	aliases   map[string]*pageSchema // a page's bare type name, where no other page has it: what a component was named before packages qualified them
	deps      *depSet
	guards    map[string]*guardFn
	engine    *engine.Engine // set once built: reads the files of an event's uploads

	cache *instCache // the instances of pages being used (instcache.go)

	mu    sync.Mutex
	subs  map[string]map[string]bool // each page session's subscribed topics, when the app has a Subscriber
	users map[string]*User           // users Identity saw, for LoadUser
}

type guardFn struct {
	fn   reflect.Value
	ctx  bool
	deps []reflect.Type
	user bool
}

// ctx keys the handlers plant for the bridge.
type ctxKey int

const (
	userCtxKey ctxKey = iota
	renderCtxKey
)

// renderPreset is one Render call's pre-set page, consumed by the mount
// it causes.
type renderPreset struct {
	component string
	value     reflect.Value // *T
}

// dep resolves one injected type for a call: the Provide registry first,
// then the Resolve adapter (the host app's own container), with the
// call's context — a request's, or the one the live socket captured at
// its upgrade.
func (b *bridge) dep(ctx context.Context, t reflect.Type) (reflect.Value, error) {
	if v, ok := b.deps.types[t]; ok {
		return v, nil
	}
	if fn := b.app.cfg.resolve; fn != nil {
		if v, ok := fn(ctx, t); ok && v != nil {
			rv := reflect.ValueOf(v)
			if !rv.Type().AssignableTo(t) {
				return reflect.Value{}, fmt.Errorf("embed: the resolver answered %s for %s", rv.Type(), t)
			}
			return rv, nil
		}
	}
	return reflect.Value{}, fmt.Errorf("embed: no %s to inject: register it in the host app's services (vuka.Resolve) or vuka.Provide it", t)
}

func (b *bridge) schema(component string) (*pageSchema, error) {
	s, ok := b.schemas[component]
	if !ok {
		s, ok = b.aliases[component]
	}
	if !ok {
		return nil, &host.Error{Code: "unknown_component", Message: "no component " + component}
	}
	return s, nil
}

// instance builds the page struct a call runs on.
func (b *bridge) instance(ctx context.Context, s *pageSchema, state map[string]any, cc *callState) (reflect.Value, *Component, error) {
	pv, err := s.hydrate(state, func(t reflect.Type) (reflect.Value, error) { return b.dep(ctx, t) })
	if err != nil {
		return reflect.Value{}, nil, err
	}
	pg := pv.Interface().(pageEmbedded).hooks()
	pg.cc = cc
	if err := cc.startSignals(s, pv); err != nil {
		return reflect.Value{}, nil, err
	}
	for _, h := range instanceHooks {
		h(ctx, b, s, pv, cc)
	}
	return pv, pg, nil
}

// begin is the instance a call runs on, and the call's recordings: the
// instance the page's last call left, when the engine says the state is the
// one that call returned (the fields it wrote since read again), else a new one
// read from the state. hit is the instance it found kept.
func (b *bridge) begin(ctx context.Context, s *pageSchema, state map[string]any, session string, v *host.Visitor, rv host.Revision, sig map[string]any, up map[string][]host.UploadEntry) (reflect.Value, *callState, *cachedInst, error) {
	if rv.Rev != 0 && len(up) == 0 { // files given to the call are read into a new instance
		if e := b.cache.take(rv.Kept, s, rv.Rev); e != nil {
			cc := callPool.Get().(*callState)
			cc.begin(session, v)
			cc.sigIn = sig
			if b.refresh(ctx, s, e, state, rv.Wrote, cc) == nil {
				if err := cc.startSignals(s, e.pv()); err != nil {
					return reflect.Value{}, nil, nil, err
				}
				return e.pv(), cc, e, nil
			}
		}
	}
	cc := callStateOf(session, v)
	cc.sigIn = sig
	cc.uploads = up
	pv, _, err := b.instance(ctx, s, state, cc)
	return pv, cc, nil, err
}

// refresh brings a kept instance to the engine's state: the fields the
// engine wrote are read from it, the dependencies are set again for the
// call, and the call's recordings are the instance's.
func (b *bridge) refresh(ctx context.Context, s *pageSchema, e *cachedInst, state map[string]any, wrote []string, cc *callState) error {
	for _, name := range wrote {
		i := s.fieldNamed(name)
		if i < 0 {
			return errNoField
		}
		fi := s.fields[i]
		fv := e.pv().Elem().FieldByIndex(fi.idx)
		fi.valueOf(fv).SetZero() // the state sent replaces the field, as on a new instance
		if raw, ok := state[name]; ok {
			if err := fi.set(fv, raw); err != nil {
				return err
			}
		} else {
			fi.valueOf(fv).SetZero()
		}
		e.fp()[i] = fi.fingerprint(fv)
	}
	for _, fi := range s.fields {
		if fi.kind.spec().inject {
			v, err := b.dep(ctx, fi.depType)
			if err != nil {
				return err
			}
			settable(e.pv().Elem().FieldByIndex(fi.idx)).Set(v)
		}
	}
	e.pv().Interface().(pageEmbedded).hooks().cc = cc
	return nil
}

var errNoField = errors.New("embed: no such field")

func callStateOf(session string, v *host.Visitor) *callState {
	cc := &callState{}
	cc.begin(session, v)
	return cc
}

// begin makes cc the recordings of a call of the session.
func (cc *callState) begin(session string, v *host.Visitor) {
	*cc = callState{session: session}
	if v != nil && v.User != nil {
		cc.user = &User{ID: v.User.ID, Perms: v.User.Perms, Data: v.User.Record}
	}
}

// invoke calls a lifecycle method or event with the instance, deps, and
// wire args.
func (b *bridge) invoke(ctx context.Context, mi *methodInfo, pv reflect.Value, wire []reflect.Value) error {
	args := []reflect.Value{pv}
	if mi.ctx {
		args = append(args, reflect.ValueOf(ctx))
	}
	for _, dt := range mi.deps {
		v, err := b.dep(ctx, dt)
		if err != nil {
			return err
		}
		args = append(args, v)
	}
	args = append(args, wire...)
	out := mi.fn.Call(args)
	if len(out) == 1 && !out[0].IsNil() {
		return out[0].Interface().(error)
	}
	return nil
}

// Context answers a template variable's read (vuka.Context).
func (b *bridge) Context(ctx context.Context, req host.ContextRequest) (host.ContextResult, error) {
	for _, v := range b.app.cfg.vars {
		if v.name == req.Name {
			vals, err := v.fn(ctx)
			if err != nil {
				return host.ContextResult{}, hostError(err)
			}
			if vals == nil {
				vals = map[string]any{}
			}
			return host.ContextResult{Values: vals}, nil
		}
	}
	return host.ContextResult{}, &host.Error{Code: "unknown_context", Message: "no template variable " + req.Name}
}

// Can answers a template's ctx.can(ability, record) (vuka.Can).
func (b *bridge) Can(ctx context.Context, req host.CanRequest) (host.CanResult, error) {
	fn := b.app.cfg.can
	if fn == nil {
		return host.CanResult{}, &host.Error{Code: "unknown_method", Message: "a template tests ability " + req.Ability + " on a record, and the app gave vuka.Can no policies"}
	}
	ok, err := fn(ctx, req.Ability, req.Record)
	if err != nil {
		return host.CanResult{}, hostError(err)
	}
	return host.CanResult{Allowed: ok}, nil
}

// flashFor is the messages a call returns: the page's own, and on a first
// render the framework's flash.
func (b *bridge) flashFor(ctx context.Context, cc *callState, mount bool) []host.Flash {
	fs := b.app.cfg.flash
	out := hostFlash(cc)
	if fs == nil {
		return out
	}
	if cc.navigate != "" && fs.write != nil && len(cc.flash) > 0 {
		for _, f := range cc.flash {
			fs.write(ctx, f.Level, f.Text) // the page it lands on reads it from the framework
		}
		out = nil
	}
	if mount && fs.read != nil {
		for _, m := range fs.read(ctx) {
			out = append(out, host.Flash{Level: m.Level, Text: m.Text})
		}
	}
	return out
}

// Mount mounts a page: presets (the prototype's, or a Render's), the
// URL-bound state on top, the identity synced, Mount run.
func (b *bridge) Mount(ctx context.Context, req host.MountRequest) (host.MountResult, error) {
	s, err := b.schema(req.Component)
	if err != nil {
		return host.MountResult{}, err
	}
	cc := callStateOf(req.Session, req.Visitor)
	// base state: the registered prototype's presets under the URL binds
	state := map[string]any{}
	for k, v := range s.preset {
		state[k] = v
	}
	for k, v := range req.State {
		state[k] = v
	}
	var pv reflect.Value
	var pg *Component
	if rp, ok := ctx.Value(renderCtxKey).(*renderPreset); ok && rp.component == s.name && rp.value.IsValid() {
		// Render's instance: its values, the URL binds on top
		pv = reflect.New(s.typ)
		pv.Elem().Set(rp.value.Elem())
		for _, fi := range s.fields {
			if fi.kind.spec().inject {
				dv, err := b.dep(ctx, fi.depType)
				if err != nil {
					return host.MountResult{}, err
				}
				settable(pv.Elem().FieldByIndex(fi.idx)).Set(dv)
			}
		}
		for _, fi := range s.fieldsOf(isRequest) {
			raw, ok := req.State[fi.name]
			if !ok {
				continue
			}
			if err := fi.set(pv.Elem().FieldByIndex(fi.idx), raw); err != nil {
				return host.MountResult{}, fmt.Errorf("%s.%s: %w", s.name, fi.name, err)
			}
		}
		pg = pv.Interface().(pageEmbedded).hooks()
		pg.cc = cc
		if err := cc.startSignals(s, pv); err != nil {
			return host.MountResult{}, err
		}
	} else {
		pv, pg, err = b.instance(ctx, s, state, cc)
		if err != nil {
			return host.MountResult{}, err
		}
	}
	// the embedding program's identity, synced into the engine's session
	var sw *host.SessionWrite
	if !s.embedded {
		sw = b.identitySync(ctx, cc)
	} else if u, ok := ctx.Value(userCtxKey).(*User); ok && u != nil {
		cc.user = u
	}
	for _, h := range mountInitHooks {
		if err := h(ctx, b, s, pv); err != nil {
			return host.MountResult{}, err
		}
	}
	if s.mount != nil {
		if err := b.invoke(ctx, s.mount, pv, nil); err != nil {
			return host.MountResult{}, hostError(err)
		}
	}
	if err := b.follow(ctx, cc); err != nil {
		return host.MountResult{}, err
	}
	if fn := b.app.cfg.onMount; fn != nil && !s.embedded {
		fn(ctx, pv.Interface())
	}
	outState, streams, fp, _ := s.emitFast(ctx, pv, nil, nil)
	// the page's struct is the one Mount made, for the page's life as in full
	// vuka: what Mount assigned from shared values stays shared
	var rev uint64
	var kept *cachedInst
	if s.keepAtMount {
		rev, kept = b.keep(s, pv, cc, fp, nil)
	}
	res := host.MountResult{State: outState, Streams: hostStreams(streams), Flash: b.flashFor(ctx, cc, !s.embedded), Owned: true, Rev: rev}
	if kept != nil {
		res.Kept = kept
	}
	if fn := b.app.cfg.feedback; fn != nil && !s.embedded {
		res.Errors, res.Old = fn(ctx)
	}
	res.Session = mergeSession(sw, cc)
	for _, h := range mountResultHooks {
		if err := h(ctx, b, s, cc, &res); err != nil {
			return host.MountResult{}, err
		}
	}
	_ = pg
	return res, nil
}

// Event runs an event method.
func (b *bridge) Event(ctx context.Context, req host.EventRequest) (host.StateResult, error) {
	s, err := b.schema(req.Component)
	if err != nil {
		return host.StateResult{}, err
	}
	mi, ok := s.events[req.Event]
	if !ok {
		return host.StateResult{}, &host.Error{Code: "unknown_event", Message: s.name + " has no event " + req.Event + didYouMean(req.Event, eventNames(s))}
	}
	pv, cc, hit, err := b.begin(ctx, s, req.State, req.Session, req.Visitor, req.Revision, req.Signals, req.Uploads)
	if err != nil {
		return host.StateResult{}, err
	}
	wire, err := wireArgs(s, mi, req.Args)
	if err != nil {
		return host.StateResult{}, err
	}
	for _, w := range wire {
		if w.Kind() == reflect.Struct {
			b.bindFiles(ctx, w)
		}
	}
	if err := b.invoke(ctx, mi, pv, wire); err != nil {
		var inv Invalid
		if errors.As(err, &inv) {
			// a refused submit: the state as sent, the field errors shown
			return host.StateResult{State: req.State, Errors: inv, Flash: b.flashFor(ctx, cc, false)}, nil
		}
		return host.StateResult{}, hostError(err)
	}
	return b.finishEvent(ctx, s, pv, cc, hit, req.Rev != 0)
}

// Load runs a deferred group's loader on the page as the engine holds it
// (its state when the load started): the engine takes the group's fields
// from the state returned. The loader runs on a goroutine of its own, so
// a panic is the group's error.
func (b *bridge) Load(ctx context.Context, req host.LoadRequest) (res host.StateResult, err error) {
	s, err := b.schema(req.Component)
	if err != nil {
		return host.StateResult{}, err
	}
	g, ok := s.groups[req.Group]
	if !ok {
		return host.StateResult{}, &host.Error{Code: "unknown_group", Message: s.name + " defers no group " + req.Group}
	}
	cc := callStateOf(req.Session, nil)
	cc.sigIn = req.Signals
	if u, ok := ctx.Value(userCtxKey).(*User); ok {
		cc.user = u
	}
	pv, _, err := b.instance(ctx, s, req.State, cc)
	if err != nil {
		return host.StateResult{}, err
	}
	defer func() {
		if r := recover(); r != nil {
			res, err = host.StateResult{}, &host.Error{Code: "error", Message: fmt.Sprintf("%s.%s: %v", s.name, g.loader.name, r)}
		}
	}()
	if err := b.invoke(ctx, g.loader, pv, nil); err != nil {
		return host.StateResult{}, hostError(err)
	}
	return b.stateResult(ctx, s, pv, cc, nil, false, false)
}

// Info delivers a broadcast.
func (b *bridge) Info(ctx context.Context, req host.InfoRequest) (host.StateResult, error) {
	s, err := b.schema(req.Component)
	if err != nil {
		return host.StateResult{}, err
	}
	if s.info == nil {
		if req.Rev != 0 {
			return host.StateResult{State: map[string]any{}, Changed: []string{}, Rev: req.Rev}, nil
		}
		return host.StateResult{State: req.State}, nil
	}
	pv, cc, hit, err := b.begin(ctx, s, req.State, req.Session, req.Visitor, req.Revision, req.Signals, nil)
	if err != nil {
		return host.StateResult{}, err
	}
	msg := Message{Topic: req.Topic}
	if req.Presence != nil {
		msg.Presence = presenceDiffOf(req.Presence)
	} else {
		if env, ok := req.Data.(map[string]any); ok {
			if name, ok := env[eventKey].(string); ok {
				msg.Event = name
				req.Data = env["data"]
			}
		}
		msg.Data, _ = json.Marshal(req.Data)
	}
	if err := b.invoke(ctx, s.info, pv, []reflect.Value{reflect.ValueOf(msg)}); err != nil {
		return host.StateResult{}, hostError(err)
	}
	return b.finish(ctx, s, pv, cc, hit, req.Rev != 0)
}

// Update takes a navigation within the page's route: the URL fields are
// bound again already (req.State).
func (b *bridge) Update(ctx context.Context, req host.UpdateRequest) (host.StateResult, error) {
	s, err := b.schema(req.Component)
	if err != nil {
		return host.StateResult{}, err
	}
	pv, cc, hit, err := b.begin(ctx, s, req.State, req.Session, req.Visitor, req.Revision, req.Signals, nil)
	if err != nil {
		return host.StateResult{}, err
	}
	mi := s.update
	if mi == nil && !s.embedded {
		mi = s.mount
	}
	if mi != nil {
		if err := b.invoke(ctx, mi, pv, nil); err != nil {
			return host.StateResult{}, hostError(err)
		}
	}
	return b.finish(ctx, s, pv, cc, hit, req.Rev != 0)
}

// Change is a bound field's write, for a page with OnChange.
func (b *bridge) Change(ctx context.Context, req host.ChangeRequest) (host.StateResult, error) {
	s, err := b.schema(req.Component)
	if err != nil {
		return host.StateResult{}, err
	}
	cc := callStateOf(req.Session, nil)
	cc.sigIn = req.Signals
	pv, _, err := b.instance(ctx, s, req.State, cc)
	if err != nil {
		return host.StateResult{}, err
	}
	if s.onChange != nil {
		if err := b.invoke(ctx, s.onChange, pv, []reflect.Value{reflect.ValueOf(req.Changed)}); err != nil {
			return host.StateResult{}, hostError(err)
		}
	}
	return b.finish(ctx, s, pv, cc, nil, false)
}

// Unmount tells the page it is gone.
func (b *bridge) Unmount(ctx context.Context, req host.UnmountRequest) error {
	defer b.leave(req.Session)
	s, err := b.schema(req.Component)
	if err != nil {
		return err
	}
	e := b.cache.take(req.Kept, s, 0)
	if s.unmount == nil {
		return nil
	}
	var pv reflect.Value
	if e != nil {
		pv = e.pv()
		pv.Interface().(pageEmbedded).hooks().cc = &callState{session: req.Session}
	} else if pv, _, err = b.instance(ctx, s, nil, &callState{session: req.Session}); err != nil {
		return err
	}
	return b.invoke(ctx, s.unmount, pv, nil)
}

// Sleep is told a page went to sleep, its state kept as bytes (host.SleepBridge):
// the instance kept for it goes, and its next call reads the state the engine
// wakes with.
func (b *bridge) Sleep(req host.UnmountRequest) {}

// Guard asks a declared guard whether the page may mount.
func (b *bridge) Guard(ctx context.Context, req host.GuardRequest) (host.GuardResult, error) {
	g, ok := b.guards[req.Guard]
	if !ok {
		return host.GuardResult{}, &host.Error{Code: "unknown_guard", Message: "no guard " + req.Guard}
	}
	var args []reflect.Value
	if g.ctx {
		args = append(args, reflect.ValueOf(ctx))
	}
	for _, dt := range g.deps {
		v, err := b.dep(ctx, dt)
		if err != nil {
			return host.GuardResult{}, err
		}
		args = append(args, v)
	}
	if g.user {
		var u *User
		if req.Visitor != nil && req.Visitor.User != nil {
			u = &User{ID: req.Visitor.User.ID, Perms: req.Visitor.User.Perms, Data: req.Visitor.User.Record}
		}
		args = append(args, reflect.ValueOf(&u).Elem())
	}
	out := g.fn.Call(args)
	if !out[0].IsNil() {
		err := out[0].Interface().(error)
		var rd *redirectErr
		if errors.As(err, &rd) {
			return host.GuardResult{Redirect: rd.url}, nil
		}
		var he *host.Error
		if errors.As(err, &he) {
			return host.GuardResult{Error: he}, nil
		}
		return host.GuardResult{Error: &host.Error{Code: "forbidden", Message: err.Error()}}, nil
	}
	return host.GuardResult{OK: true}, nil
}

// LoadUser answers the engine's user loads: the Users option, else the
// users Identity saw.
func (b *bridge) LoadUser(ctx context.Context, req host.LoadUserRequest) (host.LoadUserResult, error) {
	if b.app.cfg.users != nil {
		u, err := b.app.cfg.users(ctx, req.ID)
		if err != nil {
			return host.LoadUserResult{}, hostError(err)
		}
		return loadResult(u), nil
	}
	b.mu.Lock()
	u := b.users[req.ID]
	b.mu.Unlock()
	return loadResult(u), nil
}

func loadResult(u *User) host.LoadUserResult {
	if u == nil {
		return host.LoadUserResult{User: nil}
	}
	return host.LoadUserResult{User: userRecord(u), Perms: u.Perms}
}

// userRecord is the record templates read fields of (ctx.user.name): the
// id and name, and Data's own fields around them — a Go record's keys as
// its JSON names them.
func userRecord(u *User) any {
	rec := map[string]any{}
	if u.Data != nil {
		if b, err := json.Marshal(u.Data); err == nil {
			json.Unmarshal(b, &rec)
		}
	}
	if _, ok := rec["id"]; !ok {
		rec["id"] = u.ID
	}
	if _, ok := rec["name"]; !ok && u.Name != "" {
		rec["name"] = u.Name
	}
	return rec
}

// identitySync compares the embedding program's user (the request's, as
// Identity read it) with the engine's session and returns the write that
// aligns them.
func (b *bridge) identitySync(ctx context.Context, cc *callState) *host.SessionWrite {
	if b.app.cfg.identity == nil {
		return nil
	}
	u, ok := ctx.Value(userCtxKey).(*User)
	if !ok {
		return nil // no request in reach (a socket call): leave the session
	}
	engineID := ccVisitorID(cc) // who the engine's session says, before the sync
	if u != nil {
		b.mu.Lock()
		b.users[u.ID] = u
		b.mu.Unlock()
		cc.user = u // this call already sees the app's user
	}
	if b.app.cfg.sessions != nil {
		return nil // the framework's session is the one session: nothing to mirror
	}
	switch {
	case u != nil && engineID != u.ID:
		return &host.SessionWrite{SignIn: &host.SignIn{User: u.ID}}
	case u == nil && engineID != "":
		cc.user = nil
		return &host.SessionWrite{SignOut: true}
	}
	return nil
}

// ccVisitorID is the engine-session's signed-in id before the sync.
func ccVisitorID(cc *callState) string {
	if cc.user == nil {
		return ""
	}
	return cc.user.ID
}

// finish is a call's result once the session's subscriptions follow what
// the call subscribed to. hit is the instance the call found kept; delta says
// the engine takes a result of the fields that changed.
func (b *bridge) finish(ctx context.Context, s *pageSchema, pv reflect.Value, cc *callState, hit *cachedInst, delta bool) (host.StateResult, error) {
	if err := b.follow(ctx, cc); err != nil {
		return host.StateResult{}, err
	}
	return b.stateResult(ctx, s, pv, cc, hit, delta, true)
}

// finishEvent is finish for an event, whose result nobody else takes: the
// map it came in is the entry's to use again.
func (b *bridge) finishEvent(ctx context.Context, s *pageSchema, pv reflect.Value, cc *callState, hit *cachedInst, delta bool) (host.StateResult, error) {
	if err := b.follow(ctx, cc); err != nil {
		return host.StateResult{}, err
	}
	if hit != nil {
		hit.setReuse(true)
	}
	return b.stateResult(ctx, s, pv, cc, hit, delta, true)
}

// keep leaves the instance for the page's next call, and returns the
// revision of the state it holds. hit, the entry the call took, is given back.
func (b *bridge) keep(s *pageSchema, pv reflect.Value, cc *callState, fp []uint64, hit *cachedInst) (uint64, *cachedInst) {
	if b.cache == nil || cc.session == "" {
		return 0, nil
	}
	pv.Interface().(pageEmbedded).hooks().cc = nil // the call's recordings are the call's
	rev := revSeq.Add(1)
	e := hit
	if e == nil {
		e = &cachedInst{s: s, p: pv.UnsafePointer()}
	}
	e.setFP(fp)
	e.rev = rev
	e.at = nowMs()
	e.flags.And(^uint32(flagBusy))
	return rev, e
}

// stateResult assembles a call's result from the instance and its
// recordings: the state's fields that changed when the call found its
// instance kept and the engine takes a delta, else all of it. store keeps
// the instance for the page's next call.
func (b *bridge) stateResult(ctx context.Context, s *pageSchema, pv reflect.Value, cc *callState, hit *cachedInst, delta, store bool) (host.StateResult, error) {
	var prev []uint64
	if hit != nil && delta {
		prev = hit.fp()
	}
	var buf map[string]any
	if hit != nil && prev != nil && hit.reuse() {
		buf = mapPool.Get().(map[string]any) // a delta's map goes back once the engine has read it
	}
	state, streams, fp, changed := s.emitFast(ctx, pv, prev, buf)
	var res *host.StateResult
	if hit != nil {
		res = resPool.Get().(*host.StateResult) // nothing holds the last call's
	} else {
		res = new(host.StateResult)
	}
	*res = host.StateResult{State: state, Changed: changed, Streams: hostStreams(streams), Flash: b.flashFor(ctx, cc, false), Owned: true}
	if store {
		var e *cachedInst
		res.Rev, e = b.keep(s, pv, cc, fp, hit)
		if e != nil {
			res.Kept = e
		}
	}
	res.Session = mergeSession(nil, cc)
	for _, h := range stateResultHooks {
		if err := h(ctx, b, s, cc, res); err != nil {
			return host.StateResult{}, err
		}
	}
	out := *res
	if hit != nil {
		if hit.reuse() && prev != nil {
			out.Done = func() { clear(state); mapPool.Put(state) }
		}
		hit.setReuse(false)
		*res = host.StateResult{} // nothing is kept of what the call returned
		resPool.Put(res)
		pv.Interface().(pageEmbedded).hooks().cc = nil
		*cc = callState{}
		callPool.Put(cc)
	}
	return out, nil
}

// follow brings the session's subscriptions in line with what the call
// subscribed to, when the app has a Subscriber: new topics are asked for
// first, so a refused one leaves the page's subscriptions as they were.
func (b *bridge) follow(ctx context.Context, cc *callState) error {
	sub := b.app.cfg.subscriber
	if sub == nil || !cc.hasSubs || cc.session == "" {
		return nil
	}
	want := make(map[string]bool, len(cc.subscribe))
	for _, t := range cc.subscribe {
		want[t] = true
	}
	b.mu.Lock()
	have := b.subs[cc.session]
	b.mu.Unlock()
	var joined []string
	for _, t := range cc.subscribe {
		if have[t] || slices.Contains(joined, t) {
			continue
		}
		if err := sub.Subscribe(ctx, cc.session, t); err != nil {
			for _, j := range joined {
				sub.Unsubscribe(cc.session, j)
			}
			return refused(t, err)
		}
		joined = append(joined, t)
	}
	b.mu.Lock()
	if b.subs == nil {
		b.subs = map[string]map[string]bool{}
	}
	if len(want) == 0 {
		delete(b.subs, cc.session)
	} else {
		b.subs[cc.session] = want
	}
	b.mu.Unlock()
	for t := range have {
		if !want[t] {
			sub.Unsubscribe(cc.session, t)
		}
	}
	return nil
}

// refused is the error for a subscription the Subscriber refused.
func refused(topic string, err error) error {
	var he *host.Error
	if errors.As(err, &he) {
		return he
	}
	return &host.Error{Code: "forbidden", Message: "You can't subscribe to " + topic + "."}
}

// leave ends a gone page's subscriptions.
func (b *bridge) leave(session string) {
	sub := b.app.cfg.subscriber
	if sub == nil {
		return
	}
	b.mu.Lock()
	have := b.subs[session]
	delete(b.subs, session)
	b.mu.Unlock()
	for t := range have {
		sub.Unsubscribe(session, t)
	}
}

func mergeSession(sw *host.SessionWrite, cc *callState) *host.SessionWrite {
	if cc.signIn != "" {
		if sw == nil {
			sw = &host.SessionWrite{}
		}
		sw.SignIn = &host.SignIn{User: cc.signIn}
	}
	if cc.signOut {
		if sw == nil {
			sw = &host.SessionWrite{}
		}
		sw.SignOut = true
	}
	if sw != nil && sw.Empty() {
		return nil
	}
	return sw
}

func hostFlash(cc *callState) []host.Flash {
	var out []host.Flash
	for _, f := range cc.flash {
		out = append(out, host.Flash{Level: f.Level, Text: f.Text})
	}
	return out
}

func hostStreams(in map[string][]streamOp) map[string][]host.StreamOp {
	if in == nil {
		return nil
	}
	out := map[string][]host.StreamOp{}
	for name, ops := range in {
		for _, op := range ops {
			var rows []any
			for _, r := range op.Rows {
				rows = append(rows, jsonValue(r))
			}
			out[name] = append(out[name], host.StreamOp{Op: op.Op, Rows: rows, Keys: op.Keys, At: op.At})
		}
	}
	return out
}

// wireArgs converts an event's JSON arguments to the method's parameter
// types.
func wireArgs(s *pageSchema, mi *methodInfo, args []any) ([]reflect.Value, error) {
	if len(args) > len(mi.args) {
		return nil, &host.Error{Code: "bad_args", Message: fmt.Sprintf("%s.%s takes %d arguments, not %d", s.name, mi.name, len(mi.args), len(args))}
	}
	out := make([]reflect.Value, len(mi.args))
	for i, t := range mi.args {
		var a any
		if i < len(args) {
			a = args[i]
		}
		v := reflect.New(t)
		if spec := formSpecOf(t); spec != nil {
			if vals, ok := a.(map[string]any); ok {
				if err := spec.set(v.Elem(), vals); err != nil {
					return nil, &host.Error{Code: "bad_args", Message: fmt.Sprintf("%s.%s: argument %d: %v", s.name, mi.name, i+1, err)}
				}
			}
		} else if a != nil {
			b, err := json.Marshal(a)
			if err != nil {
				return nil, &host.Error{Code: "bad_args", Message: err.Error()}
			}
			if err := json.Unmarshal(b, v.Interface()); err != nil {
				return nil, &host.Error{Code: "bad_args", Message: fmt.Sprintf("%s.%s: argument %d: %v", s.name, mi.name, i+1, err)}
			}
		}
		out[i] = v.Elem()
	}
	return out, nil
}

// hostError maps a handler's error onto the protocol's.
func hostError(err error) error {
	var he *host.Error
	if errors.As(err, &he) {
		return he
	}
	return &host.Error{Code: "error", Message: err.Error()}
}

// didYouMean suggests the nearest name.
func didYouMean(got string, names []string) string {
	best, score := "", 3
	for _, n := range names {
		if d := editDistance(strings.ToLower(got), strings.ToLower(n)); d < score {
			best, score = n, d
		}
	}
	if best == "" {
		sort.Strings(names)
		if len(names) > 0 {
			return " (events: " + strings.Join(names, ", ") + ")"
		}
		return ""
	}
	return fmt.Sprintf(" (did you mean %s?)", best)
}

func editDistance(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(min(cur[j-1]+1, prev[j]+1), prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[lb]
}

func guardOf(fn any, deps *depSet) (*guardFn, error) {
	v := reflect.ValueOf(fn)
	t := v.Type()
	if t.Kind() != reflect.Func || t.NumOut() != 1 || !t.Out(0).Implements(errType) {
		return nil, fmt.Errorf("embed: a guard is func(ctx, [deps…,] u *vuka.User) error")
	}
	g := &guardFn{fn: v}
	i := 0
	if i < t.NumIn() && t.In(i) == ctxType {
		g.ctx = true
		i++
	}
	userType := reflect.TypeOf((*User)(nil))
	for ; i < t.NumIn(); i++ {
		p := t.In(i)
		switch {
		case p == userType && i == t.NumIn()-1:
			g.user = true
		case deps.has(p) || injectable(p):
			g.deps = append(g.deps, p)
		default:
			return nil, fmt.Errorf("embed: a guard parameter is a provided dependency or the trailing *vuka.User, not %s", p)
		}
	}
	return g, nil
}

// callPool and resPool hold the recordings and result of a call on a kept
// instance, which the call that ends takes back: a page's calls reuse them
// where an entry holding its own would hold them as long as the page lives.
var mapPool = sync.Pool{New: func() any { return map[string]any{} }}

var (
	callPool = sync.Pool{New: func() any { return new(callState) }}
	resPool  = sync.Pool{New: func() any { return new(host.StateResult) }}
)
