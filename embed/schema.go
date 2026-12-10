package vuka

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// pageSchema is a page struct resolved once, at the app's build: its
// fields as the manifest's state, its methods as the event table.
type pageSchema struct {
	typ                                    reflect.Type // the struct type (not the pointer)
	name                                   string       // the component's name: the package's and the type's (users.Index)
	typeName                               string       // the type's name, for the markup pairing and the default route
	tree                                   *tree        // the page tree its markup is in; nil is the root
	file                                   string       // the markup's path in the pages FS
	route                                  string       // the manifest route's path
	routeName                              string       // its declared name; "" for the engine's
	guards                                 []string
	layouts                                []string
	fields                                 []*fieldInfo
	events                                 map[string]*methodInfo
	computed                               map[string]reflect.Method // exported methods that return a value: markup calls them
	mount, update, info, onChange, unmount *methodInfo
	preset                                 map[string]any // the prototype's non-zero values (app.Page)
	groups                                 map[string]*groupInfo
	assertDoc, forceLive                   bool                  // NotLive, Live
	docWhy                                 string                // why the page is live; "" for a document
	keepAtMount                            bool                  // Mount's instance is kept: it holds more than its scalars, which are read again as cheaply as kept
	embedded                               bool                  // a live component: placed by a call, never routed
	shared                                 bool                  // it embeds SharedLive: rendered once for every page (shared.go)
	key                                    *keySpec              // its embed's key tag: sessions sharing a broadcast's render (broadcastkey.go)
	private                                []reflect.StructField // unexported fields: a component's own state and injected services; a page has none
}

// groupInfo is a deferred group: the fields tagged defer:"name" and the
// Load<Name> method that fills them after the first paint.
type groupInfo struct {
	name    string
	fields  []string
	visible bool // loads once its fallback is near the viewport, not at the join
	loader  *methodInfo
}

// fieldKind names a kind in the registry (kinds.go).
type fieldKind int

type fieldInfo struct {
	name      string // the state key: the field's name as written
	idx       []int
	kind      fieldKind
	wire      string // "string", "int", "float", "bool", "any"
	paramType string // what a component's prop is declared as: wire, "list" or "object"
	url       string // kindURL: the parameter it binds from
	debounce  time.Duration
	key       string // kindStream
	limit     int
	group     string // the deferred group the field loads in
	visible   bool
	initial   any // kindServer: the default tag's value
	depType   reflect.Type
	form      *formSpec           // kindForm
	class     bool                // a prop tagged vuka:"class": the caller's class, merged where the markup uses it
	required  bool                // a prop tagged vuka:"required": every tag sets it
	typ       reflect.Type        // the field's type
	field     reflect.StructField // the field, for its tags
	slot      *transpile.HostSlot // kindSlot
	validated bool                // kindForm: the app's FormValidator checks it
	probe     map[string]string   // its messages for an empty form, by field
	sig       *sigInfo            // kindState, kindDerived
	codec     *codec              // the fast form of its value (fastcodec.go); nil: the JSON path
	upload    *uploadSpec
	topic     *presenceTopic // kindPresence
}

type methodInfo struct {
	name string
	fn   reflect.Value
	// params after the receiver, classified:
	ctx      bool // first param is context.Context
	deps     []reflect.Type
	args     []reflect.Type // wire arguments, in order
	form     bool           // one trailing struct arg bound from a submit's form object
	formSpec *formSpec      // that struct read as a form, when it is one
	msg      bool           // Info: trailing Message param
}

var (
	ctxType   = reflect.TypeOf((*context.Context)(nil)).Elem()
	errType   = reflect.TypeOf((*error)(nil)).Elem()
	pageType  = reflect.TypeOf(Component{})
	msgType   = reflect.TypeOf(Message{})
	streamIfc = reflect.TypeOf((*streamField)(nil)).Elem()
)

var lifecycleNames = map[string]bool{"Mount": true, "Update": true, "Info": true, "OnChange": true, "Unmount": true}

// pageMethods are Page's own promoted methods, never events.
var pageMethods = func() map[string]bool {
	out := map[string]bool{}
	t := reflect.PtrTo(pageType)
	for i := 0; i < t.NumMethod(); i++ {
		out[t.Method(i).Name] = true
	}
	return out
}()

// schemaOf resolves the page struct behind proto (a *T embedding Page).
func schemaOf(proto any, deps *depSet) (*pageSchema, error) {
	pv := reflect.ValueOf(proto)
	if !pv.IsValid() || pv.Kind() != reflect.Ptr || pv.IsNil() || pv.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("embed: a page is a non-nil pointer to a struct embedding vuka.Component, not %T", proto)
	}
	t := pv.Elem().Type()
	s := &pageSchema{typ: t, typeName: baseTypeName(t), events: map[string]*methodInfo{}}
	if s.typeName == "" {
		return nil, fmt.Errorf("embed: a page struct needs a name (an anonymous struct has none)")
	}
	s.name = qualified(t, 1)
	embedded := false
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && (f.Type == pageType || f.Type == sharedType) {
			embedded = true
			s.shared = f.Type == sharedType
			k, err := keyOf(s, f)
			if err != nil {
				return nil, err
			}
			s.key = k
			s.fields = append(s.fields, &fieldInfo{name: f.Name, idx: f.Index, kind: kindPageEmbed})
			continue
		}
		if !f.IsExported() && !isStateType(f.Type) && !isPresence(f.Type) {
			s.private = append(s.private, f)
			continue
		}
		fi, err := fieldOf(f, deps)
		if err != nil {
			return nil, fmt.Errorf("embed: %s.%s: %w", s.name, f.Name, err)
		}
		if fi != nil {
			s.fields = append(s.fields, fi)
		}
	}
	if !embedded {
		return nil, fmt.Errorf("embed: %s doesn't embed vuka.Component (by value)", s.name)
	}
	s.presetFrom(pv.Elem())
	pt := reflect.PtrTo(t)
	for i := 0; i < pt.NumMethod(); i++ {
		m := pt.Method(i)
		if pageMethods[m.Name] || m.Name == "Head" {
			continue // Head is the host framework's, read through OnMount: never an event
		}
		if m.Name == "Title" || m.Name == "Crumbs" {
			if err := checkPageMethod(m); err != nil {
				return nil, fmt.Errorf("embed: %s.%s: %w", s.name, m.Name, err)
			}
		}
		if isComputed(m.Type) {
			if s.computed == nil {
				s.computed = map[string]reflect.Method{}
			}
			s.computed[m.Name] = m
			continue
		}
		mi, err := methodOf(m, deps)
		if err != nil {
			return nil, fmt.Errorf("embed: %s.%s: %w", s.name, m.Name, err)
		}
		switch m.Name {
		case "Mount":
			s.mount = mi
		case "Update":
			s.update = mi
		case "Info":
			s.info = mi
		case "OnChange":
			s.onChange = mi
		case "Unmount":
			s.unmount = mi
		default:
			s.events[m.Name] = mi
		}
	}
	if err := s.checkKey(); err != nil {
		return nil, err
	}
	if s.info != nil && !s.info.msg {
		return nil, fmt.Errorf("embed: %s.Info takes a trailing vuka.Message", s.name)
	}
	if err := s.bindGroups(); err != nil {
		return nil, err
	}
	s.buildCodecs()
	return s, nil
}

// buildCodecs gives each state field the fast form of its value, where its
// type has one.
func (s *pageSchema) buildCodecs() {
	probe := reflect.New(s.typ).Elem()
	s.keepAtMount = false
	for _, fi := range s.fields {
		if fi.kind.spec().state && fi.codec == nil {
			fi.codec = fi.fastCodec(fi.valueOf(probe.FieldByIndex(fi.idx)).Type())
		}
		if fi.kind.spec().state && (fi.codec == nil || !fi.codec.flat) {
			s.keepAtMount = true
		}
	}
}

// bindGroups pairs each deferred group with its loader, Load<Group>,
// which is no event: the browser can't call it.
func (s *pageSchema) bindGroups() error {
	for _, fi := range s.fields {
		if fi.group == "" {
			continue
		}
		g := s.groups[fi.group]
		if g == nil {
			if s.groups == nil {
				s.groups = map[string]*groupInfo{}
			}
			g = &groupInfo{name: fi.group, visible: fi.visible}
			s.groups[fi.group] = g
		}
		if g.visible != fi.visible {
			return fmt.Errorf("embed: %s.%s: group %s loads on the join for one field and when seen for another", s.name, fi.name, g.name)
		}
		g.fields = append(g.fields, fi.name)
	}
	for _, name := range sortedKeys(s.groups) {
		g := s.groups[name]
		method := "Load" + strings.ToUpper(name[:1]) + name[1:]
		mi, ok := s.events[method]
		if !ok {
			return fmt.Errorf("embed: %s defers group %s (%s) and has no %s(ctx) error method to load it%s", s.name, name, strings.Join(g.fields, ", "), method, didYouMean(method, eventNames(s)))
		}
		if len(mi.args) > 0 || mi.msg {
			return fmt.Errorf("embed: %s.%s loads a group: it takes a context and dependencies, no arguments", s.name, method)
		}
		g.loader = mi
		delete(s.events, method)
	}
	return nil
}

func fieldOf(f reflect.StructField, deps *depSet) (*fieldInfo, error) {
	fi, err := classify(f, deps)
	if fi == nil || err != nil {
		return nil, err
	}
	if tag := f.Tag.Get("defer"); tag != "" {
		if fi.kind != kindPlain {
			return nil, fmt.Errorf("defer: only a plain state field loads after the first paint, not %s", f.Type.Name())
		}
		name, when, _ := strings.Cut(tag, ",")
		if !validGroup(name) {
			return nil, fmt.Errorf("defer:%q: a group is a name: a letter, then letters and digits", tag)
		}
		switch when {
		case "":
		case "visible":
			fi.visible = true
		default:
			return nil, fmt.Errorf("defer:%q: loads on the join, or `visible` once its fallback is seen", tag)
		}
		fi.group = name
	}
	return fi, nil
}

// presetFrom records the prototype's non-zero values as per-route
// presets, and the default tags as initials.
func (s *pageSchema) presetFrom(proto reflect.Value) {
	s.preset = map[string]any{}
	for _, fi := range s.fields {
		if !fi.kind.spec().preset {
			continue
		}
		v := proto.FieldByIndex(fi.idx)
		switch {
		case !v.IsZero():
			s.preset[fi.name] = jsonValue(fieldValue(v, fi))
		case fi.initial != nil:
			s.preset[fi.name] = fi.initial
		}
	}
}

// takePrivate makes a component's unexported fields its own state and
// injected services, as full vuka does: a page ignores them.
func (s *pageSchema) takePrivate(proto any, deps *depSet) error {
	for _, f := range s.private {
		fi, err := privateOf(f, deps)
		if err != nil {
			return fmt.Errorf("embed: %s.%s: %w", s.name, f.Name, err)
		}
		if fi != nil {
			s.fields = append(s.fields, fi)
		}
	}
	s.private = nil
	s.presetFrom(reflect.ValueOf(proto).Elem())
	s.buildCodecs()
	return nil
}

func validGroup(s string) bool {
	for i, r := range s {
		if !(r == '_' || r < unicode.MaxASCII && unicode.IsLetter(r) || i > 0 && '0' <= r && r <= '9') {
			return false
		}
	}
	return s != ""
}

const pkgPath = "github.com/vuka-lang/vuka/embed/v2"

// injectable reports whether a field's or parameter's type is a
// dependency by shape: a pointer, or an interface other than the empty
// one (an `any` field is state of kind "any"; context.Context and the
// markers are classified before this).
func injectable(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Ptr:
		return true
	case reflect.Interface:
		return t.NumMethod() > 0
	}
	return false
}

func wireOf(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "int"
	case reflect.Float32, reflect.Float64:
		return "float"
	case reflect.Bool:
		return "bool"
	}
	return "any"
}

// isComputed reports whether a method of type t returns a value, or a value
// and an error: markup calls it ({Crumbs()}); a method returning an error
// alone, or nothing, is an event.
func isComputed(t reflect.Type) bool {
	switch t.NumOut() {
	case 1:
		return !t.Out(0).Implements(errType)
	case 2:
		return t.Out(1).Implements(errType)
	}
	return false
}

// computedNames are the names of the computed methods markup calls, sorted.
// htmlMethodNames are the computed methods that return vuka.HTML: markup
// the struct trusts, which a tag may give a prop of markup.
func (s *pageSchema) htmlMethodNames() []string {
	var out []string
	for n, m := range s.computed {
		if m.Type.NumOut() > 0 && m.Type.Out(0) == htmlType {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func (s *pageSchema) computedNames() []string {
	out := make([]string, 0, len(s.computed))
	for n := range s.computed {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func methodOf(m reflect.Method, deps *depSet) (*methodInfo, error) {
	mi := &methodInfo{name: m.Name, fn: m.Func}
	t := m.Type
	// returns: none, or error
	switch t.NumOut() {
	case 0:
	case 1:
		if !t.Out(0).Implements(errType) {
			return nil, fmt.Errorf("returns %s: a page method returns error or nothing", t.Out(0))
		}
	default:
		return nil, fmt.Errorf("returns %d values: a page method returns error or nothing", t.NumOut())
	}
	i := 1 // after the receiver
	if i < t.NumIn() && t.In(i) == ctxType {
		mi.ctx = true
		i++
	}
	for ; i < t.NumIn(); i++ {
		p := t.In(i)
		switch {
		case (deps != nil && deps.has(p)) || injectable(p):
			if len(mi.args) > 0 || mi.msg {
				return nil, fmt.Errorf("dependency %s after an argument: dependencies come first", p)
			}
			mi.deps = append(mi.deps, p)
		case p == msgType:
			if i != t.NumIn()-1 {
				return nil, fmt.Errorf("vuka.Message must be the last parameter")
			}
			mi.msg = true
		case p.Kind() == reflect.Struct && wireOf(p) == "any":
			if i != t.NumIn()-1 {
				return nil, fmt.Errorf("a form struct must be the last parameter")
			}
			mi.form = true
			mi.args = append(mi.args, p)
			if spec, err := buildFormSpec(p); err == nil {
				mi.formSpec = spec
			}
		default:
			mi.args = append(mi.args, p)
		}
	}
	return mi, nil
}

// lowerFirst is the URL parameter a field names by default: the leading
// initialism lowered whole — ID → id, OrderID's O → orderID, Step → step.
func lowerFirst(s string) string {
	rs := []rune(s)
	n := 0
	for n < len(rs) && unicode.IsUpper(rs[n]) {
		n++
	}
	if n == 0 {
		return s
	}
	if n < len(rs) && unicode.IsLower(rs[n]) && n > 1 {
		n-- // the run's last upper starts the next word (IDValue → idValue)
	}
	for i := 0; i < n; i++ {
		rs[i] = unicode.ToLower(rs[i])
	}
	return string(rs)
}

// jsonValue round-trips v to its JSON shape (numbers as float64), the
// shape state maps hold.
func jsonValue(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	json.Unmarshal(b, &out)
	return out
}

// hydrate builds a fresh *T from the state the engine sent; dep resolves
// the injected fields, with the call's context bound. It and emit are the
// codec of the state the engine holds between calls: every field's JSON
// shape, unexported fields included.
func (s *pageSchema) hydrate(state map[string]any, dep func(reflect.Type) (reflect.Value, error)) (reflect.Value, error) {
	pv := reflect.New(s.typ)
	for _, fi := range s.fields {
		fv := pv.Elem().FieldByIndex(fi.idx)
		switch k := fi.kind.spec(); {
		case k.inject:
			v, err := dep(fi.depType)
			if err != nil {
				return reflect.Value{}, fmt.Errorf("%s.%s: %w", s.name, fi.name, err)
			}
			settable(fv).Set(v)
		case k.state:
			raw, ok := state[fi.name]
			if !ok {
				continue
			}
			if err := fi.set(fv, raw); err != nil {
				return reflect.Value{}, fmt.Errorf("%s.%s: %w", s.name, fi.name, err)
			}
		}
	}
	return pv, nil
}

// emit is the instance's state after a call, and its streams' recorded
// operations.
func (s *pageSchema) emit(ctx context.Context, pv reflect.Value) (map[string]any, map[string][]streamOp, error) {
	state := map[string]any{}
	var streams map[string][]streamOp
	for _, fi := range s.fields {
		fv := pv.Elem().FieldByIndex(fi.idx)
		k := fi.kind.spec()
		switch {
		case k.state:
			state[fi.name] = fi.get(fv)
		case k.drain != nil:
			if ops := k.drain(fv); len(ops) > 0 {
				if streams == nil {
					streams = map[string][]streamOp{}
				}
				streams[fi.name] = ops
			}
		}
	}
	return state, streams, nil
}

// emitFast is emit with each state field's fingerprint taken: prev, the
// fingerprints the last call left (nil: none), tells the fields the call
// changed, and only those are encoded. changed is nil without prev.
func (s *pageSchema) emitFast(ctx context.Context, pv reflect.Value, prev []uint64, buf map[string]any) (state map[string]any, streams map[string][]streamOp, fp []uint64, changed []string) {
	state = buf
	if state == nil {
		state = map[string]any{}
	} else {
		clear(state)
	}
	fp = prev // updated in place, each field compared before it is written
	if fp == nil {
		fp = make([]uint64, len(s.fields))
	} else {
		changed = []string{}
	}
	for i, fi := range s.fields {
		fv := pv.Elem().FieldByIndex(fi.idx)
		k := fi.kind.spec()
		switch {
		case k.state:
			if k.emit != nil || k.hydrate != nil {
				fp[i] = 0
				state[fi.name] = fi.get(fv)
				if prev != nil {
					changed = append(changed, fi.name)
				}
				continue
			}
			h := fi.fingerprint(fv)
			same := prev != nil && prev[i] == h
			fp[i] = h
			if same {
				continue
			}
			state[fi.name] = fi.get(fv)
			if prev != nil {
				changed = append(changed, fi.name)
			}
		case k.drain != nil:
			if ops := k.drain(fv); len(ops) > 0 {
				if streams == nil {
					streams = map[string][]streamOp{}
				}
				streams[fi.name] = ops
			}
		}
	}
	return state, streams, fp, changed
}

// fieldNamed is the position of the state field called name in s.fields, -1
// for none.
func (s *pageSchema) fieldNamed(name string) int {
	for i, fi := range s.fields {
		if fi.name == name && fi.kind.spec().state {
			return i
		}
	}
	return -1
}

// qualified is the page type's name behind its package's last n path
// elements (users.Index; n=2: admin.users.Index), a version element
// (v2) counting with the one before it.
func qualified(t reflect.Type, n int) string {
	parts := strings.Split(t.PkgPath(), "/")
	for len(parts) > 1 && isVersionElem(parts[len(parts)-1]) {
		parts = parts[:len(parts)-1]
	}
	if n > len(parts) {
		n = len(parts)
	}
	return strings.Join(parts[len(parts)-n:], ".") + "." + t.Name()
}

func isVersionElem(s string) bool {
	if len(s) < 2 || s[0] != 'v' {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// pkgName is the page type's package, as its qualified name has it.
func pkgName(t reflect.Type) string {
	q := qualified(t, 1)
	return q[:strings.LastIndex(q, ".")]
}

// qualifyNames widens the names two packages of one name share
// (a.users.Index, b.users.Index), until each page's is its own.
func qualifyNames(schemas []*pageSchema) {
	for n := 2; ; n++ {
		count := map[string]int{}
		for _, s := range schemas {
			count[s.name]++
		}
		widened := false
		for _, s := range schemas {
			if count[s.name] > 1 && qualified(s.typ, n) != s.name {
				s.name = qualified(s.typ, n)
				widened = true
			}
		}
		if !widened {
			return
		}
	}
}

// baseTypeName is a type's name without the type arguments of an
// instantiation: TfGrid[Task] pairs with the file of TfGrid.
func baseTypeName(t reflect.Type) string {
	n := t.Name()
	if i := strings.IndexByte(n, '['); i >= 0 {
		n = n[:i]
	}
	return n
}

// Crumb is a link of a page's breadcrumbs: what its Crumbs method returns a
// list of. Href "" is the page itself.
type Crumb struct {
	Label string
	Href  string
}

// checkPageMethod holds a page's Title and Crumbs to their shapes: they are
// read by the engine for the document and the layouts, so they take no
// arguments (the page's state is what they read) and give a string, or a
// list of Crumb (or a struct with Label and Href), with an optional error.
func checkPageMethod(m reflect.Method) error {
	t := m.Type
	if t.NumIn() != 1 {
		return fmt.Errorf("%s takes no arguments: it reads the page's state", m.Name)
	}
	if t.NumOut() == 0 || t.NumOut() > 2 || t.NumOut() == 2 && t.Out(1) != reflect.TypeFor[error]() {
		return fmt.Errorf("%s returns its value, and an error if it can fail", m.Name)
	}
	out := t.Out(0)
	switch m.Name {
	case "Title":
		if out.Kind() != reflect.String {
			return fmt.Errorf("Title returns a string, not %s", out)
		}
	case "Crumbs":
		if out.Kind() != reflect.Slice || out.Elem().Kind() != reflect.Struct {
			return fmt.Errorf("Crumbs returns a list of crumbs ([]vuka.Crumb), not %s", out)
		}
		for _, f := range []string{"Label", "Href"} {
			if _, ok := out.Elem().FieldByName(f); !ok {
				return fmt.Errorf("a crumb has Label and Href, and %s has no %s", out.Elem(), f)
			}
		}
	}
	return nil
}

// liveWhy is why a page can't be a document: what in it needs a joined page
// to reach it; "" when nothing does.
func (s *pageSchema) liveWhy() string {
	switch {
	case s.update != nil:
		return "its Update"
	case s.info != nil:
		return "its Info"
	case s.onChange != nil:
		return "its OnChange"
	case len(s.groups) > 0:
		return "its deferred fields"
	}
	for _, f := range s.fields {
		switch f.kind {
		case kindStream:
			return "its stream " + f.name
		case kindBind:
			return "its bound field " + f.name
		case kindPresence:
			return "its presence list " + f.name
		}
	}
	return ""
}
