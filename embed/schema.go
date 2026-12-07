package vuka

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"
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
	mount, update, info, onChange, unmount *methodInfo
	preset                                 map[string]any // the prototype's non-zero values (app.Page)
	groups                                 map[string]*groupInfo
	computed                               []*computedInfo
	embedded                               bool // a live component: placed by a call, never routed
}

// groupInfo is a deferred group: the fields tagged defer:"name" and the
// Load<Name> method that fills them after the first paint.
type groupInfo struct {
	name    string
	fields  []string
	visible bool // loads once its fallback is near the viewport, not at the join
	loader  *methodInfo
}

// computedInfo is a value-returning method: its result is a state field
// the markup reads by the method's name, recomputed after every call.
type computedInfo struct {
	name string
	fn   reflect.Value
	ctx  bool
	wire string
	kind string // the param type of its result
}

type fieldKind int

const (
	kindPlain fieldKind = iota // string/int/float/bool/any: host state
	kindURL
	kindState // a live component's own state (State[T])
	kindBind
	kindStream
	kindDep // a provided type: injected, never state
	kindPageEmbed
	kindSkip
)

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
	initial   any // kindState: the default tag's value
	depType   reflect.Type
}

type methodInfo struct {
	name string
	fn   reflect.Value
	// params after the receiver, classified:
	ctx  bool // first param is context.Context
	deps []reflect.Type
	args []reflect.Type // wire arguments, in order
	form bool           // one trailing struct arg bound from a submit's form object
	msg  bool           // Info: trailing Message param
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
	s := &pageSchema{typ: t, typeName: t.Name(), events: map[string]*methodInfo{}}
	if s.typeName == "" {
		return nil, fmt.Errorf("embed: a page struct needs a name (an anonymous struct has none)")
	}
	s.name = qualified(t, 1)
	embedded := false
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type == pageType {
			embedded = true
			s.fields = append(s.fields, &fieldInfo{name: f.Name, idx: f.Index, kind: kindPageEmbed})
			continue
		}
		if !f.IsExported() {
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
	// the prototype's non-zero values are per-route presets and signal
	// initials
	s.preset = map[string]any{}
	for _, fi := range s.fields {
		v := pv.Elem().FieldByIndex(fi.idx)
		switch fi.kind {
		case kindPlain, kindURL, kindBind, kindState:
			switch {
			case !v.IsZero():
				s.preset[fi.name] = jsonValue(fieldValue(v, fi))
			case fi.initial != nil:
				s.preset[fi.name] = fi.initial
			}
		}
	}
	pt := reflect.PtrTo(t)
	for i := 0; i < pt.NumMethod(); i++ {
		m := pt.Method(i)
		if pageMethods[m.Name] || m.Name == "Head" {
			continue // Head is the host framework's, read through OnMount: never an event
		}
		if c := computedOf(m); c != nil {
			s.computed = append(s.computed, c)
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
	if s.info != nil && !s.info.msg {
		return nil, fmt.Errorf("embed: %s.Info takes a trailing vuka.Message", s.name)
	}
	if err := s.bindGroups(); err != nil {
		return nil, err
	}
	return s, nil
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

// computedOf is the method m as a computed value, nil when it is none: it
// takes a context at most and returns a value, or a value and an error;
// the lifecycle names are never one.
func computedOf(m reflect.Method) *computedInfo {
	t := m.Type
	if lifecycleNames[m.Name] || t.NumIn() > 2 || t.NumOut() == 0 || t.NumOut() > 2 {
		return nil
	}
	if t.NumOut() == 1 && t.Out(0).Implements(errType) || t.NumOut() == 2 && !t.Out(1).Implements(errType) {
		return nil
	}
	c := &computedInfo{name: m.Name, fn: m.Func, wire: wireOf(t.Out(0)), kind: paramType(t.Out(0))}
	if t.NumIn() == 2 {
		if t.In(1) != ctxType {
			return nil
		}
		c.ctx = true
	}
	return c
}

func fieldOf(f reflect.StructField, deps *depSet) (*fieldInfo, error) {
	if f.Tag.Get("vuka") == "-" {
		return nil, nil
	}
	fi := &fieldInfo{name: f.Name, idx: f.Index}
	t := f.Type
	tn := t.Name()
	switch {
	case deps != nil && deps.has(t):
		fi.kind, fi.depType = kindDep, t
		return fi, nil
	case injectable(t):
		// a non-marker pointer or interface is a dependency: the Provide
		// registry's, or the Resolve adapter's (the host app's container)
		fi.kind, fi.depType = kindDep, t
		return fi, nil
	case strings.HasPrefix(tn, "URL[") && t.PkgPath() == pkgPath:
		fi.kind = kindURL
		fi.wire = wireOf(t.Field(0).Type)
		fi.url = f.Tag.Get("url")
		if fi.url == "" {
			fi.url = lowerFirst(f.Name)
		}
	case strings.HasPrefix(tn, "State[") && t.PkgPath() == pkgPath:
		fi.kind = kindState
		fi.wire = wireOf(t.Field(0).Type)
		fi.paramType = paramType(t.Field(0).Type)
		if d := f.Tag.Get("default"); d != "" {
			var v any
			if err := json.Unmarshal([]byte(d), &v); err != nil {
				return nil, fmt.Errorf("default %q isn't JSON", d)
			}
			fi.initial = v
		}
	case strings.HasPrefix(tn, "Bind[") && t.PkgPath() == pkgPath:
		fi.kind = kindBind
		fi.wire = wireOf(t.Field(0).Type)
		if d := f.Tag.Get("debounce"); d != "" {
			dd, err := time.ParseDuration(d)
			if err != nil {
				return nil, fmt.Errorf("debounce %q isn't a duration", d)
			}
			fi.debounce = dd
		}
	case strings.HasPrefix(tn, "Stream[") && t.PkgPath() == pkgPath:
		fi.kind = kindStream
		fi.key = f.Tag.Get("key")
		if fi.key == "" {
			fi.key = "id"
		}
		if l := f.Tag.Get("limit"); l != "" {
			if _, err := fmt.Sscanf(l, "%d", &fi.limit); err != nil {
				return nil, fmt.Errorf("limit %q isn't a number", l)
			}
		}
	default:
		fi.kind = kindPlain
		fi.wire = wireOf(t)
		fi.paramType = paramType(t)
	}
	if tag := f.Tag.Get("defer"); tag != "" {
		if fi.kind != kindPlain {
			return nil, fmt.Errorf("defer: only a plain state field loads after the first paint, not %s", tn)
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

// fieldValue is the field's wire value: markers unwrap to their inner
// value.
func fieldValue(v reflect.Value, fi *fieldInfo) any {
	switch fi.kind {
	case kindURL, kindBind, kindState:
		return v.Field(0).Interface()
	default:
		return v.Interface()
	}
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
// the injected fields, with the call's context bound.
func (s *pageSchema) hydrate(state map[string]any, dep func(reflect.Type) (reflect.Value, error)) (reflect.Value, error) {
	pv := reflect.New(s.typ)
	for _, fi := range s.fields {
		fv := pv.Elem().FieldByIndex(fi.idx)
		switch fi.kind {
		case kindDep:
			v, err := dep(fi.depType)
			if err != nil {
				return reflect.Value{}, fmt.Errorf("%s.%s: %w", s.name, fi.name, err)
			}
			fv.Set(v)
		case kindPlain, kindURL, kindBind, kindState:
			raw, ok := state[fi.name]
			if !ok {
				continue
			}
			if err := setJSON(fv, fi, raw); err != nil {
				return reflect.Value{}, fmt.Errorf("%s.%s: %w", s.name, fi.name, err)
			}
		}
	}
	return pv, nil
}

func setJSON(fv reflect.Value, fi *fieldInfo, raw any) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	dst := fv
	switch fi.kind {
	case kindURL, kindBind, kindState:
		dst = fv.Field(0)
	}
	return json.Unmarshal(b, dst.Addr().Interface())
}

// emit is the instance's state after a call, and its streams' recorded
// operations.
func (s *pageSchema) emit(ctx context.Context, pv reflect.Value) (map[string]any, map[string][]streamOp, error) {
	state := map[string]any{}
	var streams map[string][]streamOp
	for _, fi := range s.fields {
		fv := pv.Elem().FieldByIndex(fi.idx)
		switch fi.kind {
		case kindPlain, kindURL, kindBind, kindState:
			state[fi.name] = jsonValue(fieldValue(fv, fi))
		case kindStream:
			if ops := fv.Addr().Interface().(streamField).takeOps(); len(ops) > 0 {
				if streams == nil {
					streams = map[string][]streamOp{}
				}
				streams[fi.name] = ops
			}
		}
	}
	for _, c := range s.computed {
		args := []reflect.Value{pv}
		if c.ctx {
			args = append(args, reflect.ValueOf(ctx))
		}
		out := c.fn.Call(args)
		if len(out) == 2 && !out[1].IsNil() {
			return nil, nil, hostError(out[1].Interface().(error))
		}
		state[c.name] = jsonValue(out[0].Interface())
	}
	return state, streams, nil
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
