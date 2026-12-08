package vuka

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// The packages an embed page's markup imports (its <script lang="go">) run
// in process: the app registers their exported functions, constants and
// variables, as `vuka generate imports` writes the registration into the
// app's package, and a call in markup — {strings.ToUpper(Title)}, or a
// method of what a call returns, {money.New(Fee).Format("TZS")} — goes to
// the registered function when the page renders. Arguments come from the
// page's state as JSON read into the function's parameters; the result is
// written back as JSON, so what crosses is data.

var imports = struct {
	sync.RWMutex
	m map[string]any
}{m: map[string]any{}}

// RegisterImports registers members of imported packages by import path
// and name ("strings.ToUpper"): a func, or a value made by Const, Var or
// Type. The generated registry calls it from init.
func RegisterImports(members map[string]any) {
	imports.Lock()
	defer imports.Unlock()
	for k, v := range members {
		imports.m[k] = v
	}
}

// Registered lists the registered names, sorted.
func Registered() []string {
	imports.RLock()
	defer imports.RUnlock()
	out := make([]string, 0, len(imports.m))
	for k := range imports.m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type constMember struct{ v any }
type varMember struct{ p reflect.Value }
type typeMember struct{ t reflect.Type }

// Const registers a package's constant.
func Const(v any) any { return constMember{v} }

// Var registers a package's variable by its address: markup reads its
// value when it renders.
func Var[T any](p *T) any { return varMember{reflect.ValueOf(p)} }

// Type registers a package's named type of a basic kind, for a conversion
// in markup: time.Duration(5).
func Type[T any]() any { return typeMember{reflect.TypeFor[T]()} }

// Call runs a registered function and the steps over its result: the
// engine's call for a call expression of the markup.
func (b *bridge) Call(ctx context.Context, req host.CallRequest) (res host.CallResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &host.Error{Code: "call_failed", Message: fmt.Sprintf("%s panicked: %v", req.Name, r)}
		}
	}()
	if req.Self {
		return b.callMethod(ctx, req)
	}
	imports.RLock()
	m, ok := imports.m[req.Name]
	imports.RUnlock()
	if !ok {
		return res, &host.Error{Code: "unknown_function", Message: fmt.Sprintf("%s isn't registered: run vuka generate imports, and rebuild", req.Name)}
	}
	var v reflect.Value
	switch m := m.(type) {
	case constMember:
		v = reflect.ValueOf(m.v)
	case varMember:
		v = m.p.Elem()
	case typeMember:
		if len(req.Args) != 1 {
			return res, callErr(req.Name, "converts one value")
		}
		a, err := fromData(req.Args[0], m.t)
		if err != nil {
			return res, callErr(req.Name, err.Error())
		}
		v = a
	default:
		out, err := invoke(req.Name, reflect.ValueOf(m), req.Args)
		if err != nil {
			return res, err
		}
		v = out
	}
	for _, s := range req.Then {
		if v, err = step(v, s); err != nil {
			return res, err
		}
	}
	data, err := toData(v)
	if err != nil {
		return res, callErr(req.Name, err.Error())
	}
	return host.CallResult{Value: data}, nil
}

func callErr(name, msg string) error {
	return &host.Error{Code: "call_failed", Message: name + ": " + msg}
}

// invoke calls fn with args read from data; a trailing error result is the
// call's error.
func invoke(name string, fn reflect.Value, args []any) (reflect.Value, error) {
	if fn.Kind() != reflect.Func {
		if len(args) > 0 {
			return reflect.Value{}, callErr(name, "isn't a function: it takes no arguments")
		}
		return fn, nil
	}
	t := fn.Type()
	n := t.NumIn()
	if t.IsVariadic() {
		if len(args) < n-1 {
			return reflect.Value{}, callErr(name, fmt.Sprintf("takes at least %d arguments, not %d", n-1, len(args)))
		}
	} else if len(args) != n {
		return reflect.Value{}, callErr(name, fmt.Sprintf("takes %d arguments, not %d", n, len(args)))
	}
	in := make([]reflect.Value, len(args))
	for i, a := range args {
		pt := t.In(min(i, n-1))
		if t.IsVariadic() && i >= n-1 {
			pt = t.In(n - 1).Elem()
		}
		v, err := fromData(a, pt)
		if err != nil {
			return reflect.Value{}, callErr(name, fmt.Sprintf("argument %d: %v", i+1, err))
		}
		in[i] = v
	}
	out := fn.Call(in)
	switch len(out) {
	case 0:
		return reflect.Value{}, callErr(name, "returns nothing")
	case 1:
		return out[0], nil
	case 2:
		if e, ok := out[1].Interface().(error); ok && e != nil {
			return reflect.Value{}, callErr(name, e.Error())
		}
		return out[0], nil
	}
	return reflect.Value{}, callErr(name, "returns more than a value and an error")
}

// step is a method called on v, or a field read.
func step(v reflect.Value, s host.CallStep) (reflect.Value, error) {
	if !v.IsValid() {
		return v, callErr(s.Name, "has no value to step into")
	}
	if s.Field {
		e := v
		for e.Kind() == reflect.Pointer || e.Kind() == reflect.Interface {
			if e.IsNil() {
				return e, callErr(s.Name, "reads a field of nothing")
			}
			e = e.Elem()
		}
		if e.Kind() != reflect.Struct {
			return e, callErr(s.Name, "reads a field of a "+e.Kind().String())
		}
		f := e.FieldByName(s.Name)
		if !f.IsValid() || !f.CanInterface() {
			return e, callErr(s.Name, "no field "+s.Name+" in "+e.Type().String())
		}
		return f, nil
	}
	m := v.MethodByName(s.Name)
	if !m.IsValid() && v.Kind() != reflect.Pointer {
		p := reflect.New(v.Type())
		p.Elem().Set(v)
		m = p.MethodByName(s.Name)
	}
	if !m.IsValid() {
		return v, callErr(s.Name, "no method "+s.Name+" on "+v.Type().String())
	}
	return invoke(s.Name, m, s.Args)
}

// fromData reads the JSON value a into a value of type t.
func fromData(a any, t reflect.Type) (reflect.Value, error) {
	if a == nil {
		return reflect.Zero(t), nil
	}
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 {
		return reflect.ValueOf(a), nil
	}
	b, err := json.Marshal(a)
	if err != nil {
		return reflect.Value{}, err
	}
	p := reflect.New(t)
	if err := json.Unmarshal(b, p.Interface()); err != nil {
		return reflect.Value{}, fmt.Errorf("%s doesn't read as %s", strings.TrimSpace(string(b)), t)
	}
	return p.Elem(), nil
}

// toData is v written as data: what encoding/json makes of it, read back.
func toData(v reflect.Value) (any, error) {
	if !v.IsValid() {
		return nil, nil
	}
	b, err := json.Marshal(v.Interface())
	if err != nil {
		return nil, err
	}
	var out any
	return out, json.Unmarshal(b, &out)
}

// goHome says where a page's Go is, for the errors that send a script's Go
// there: "`Counter` in handlers/pages".
func goHome(s *pageSchema) string {
	if s.typ == nil {
		return ""
	}
	pkg := s.typ.PkgPath()
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Path != "" {
		if rel, ok := strings.CutPrefix(pkg, bi.Main.Path+"/"); ok {
			pkg = rel
		}
	}
	return "`" + s.typ.Name() + "` in " + pkg
}

// importChecker type-checks s's markup calls of imported packages, when the
// app checks (Dev, or Check): against the page's struct, in the module the
// program's source is in.
func importChecker(c *config, s *pageSchema) transpile.HostChecker {
	if !c.checkImports {
		return nil
	}
	root := moduleRoot(c)
	if root == "" {
		return nil
	}
	ck := &embedimports.Checker{Root: root}
	if s != nil && s.typ != nil && s.typ.PkgPath() != "" {
		ck.Page = &embedimports.PageType{PkgPath: s.typ.PkgPath(), Name: s.typ.Name()}
	}
	return ck
}

// checked is the templates with the import checker of a template of no page
// (a component's).
func checked(c *config, ts []transpile.HostTemplate) []transpile.HostTemplate {
	ck := importChecker(c, nil)
	if ck == nil {
		return ts
	}
	out := slices.Clone(ts)
	for i := range out {
		if out[i].Checker == nil {
			out[i].Checker = ck
		}
	}
	return out
}

// moduleRoot is the directory of the go.mod the program's source is in: the
// pages directory's, else the working directory's. "" when there is none (a
// deployed binary has no source to check).
func moduleRoot(c *config) string {
	starts := []string{}
	if c.pagesDir != "" {
		starts = append(starts, c.pagesDir)
	}
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	for _, d := range starts {
		d, err := filepath.Abs(d)
		if err != nil {
			continue
		}
		for {
			if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
				return d
			}
			up := filepath.Dir(d)
			if up == d {
				break
			}
			d = up
		}
	}
	return ""
}

var callName = regexp.MustCompile(`"call":"([^"]+)"(,"self":true)?`)

// CalledImports are the names of the registered-package members a manifest
// calls.
func calledImports(manifest []byte) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range callName.FindAllSubmatch(manifest, -1) {
		if n := string(m[1]); len(m[2]) == 0 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Check compiles the pages the way Ready does, with the calls their markup
// makes of imported packages type-checked against the program's source, and
// reports the calls of members the registry doesn't hold: the generated
// registry (vuka generate imports) is stale. Call it before the app serves:
// vuka:check does.
func (a *App) Check(ctx context.Context) error {
	a.mu.Lock()
	prev := a.cfg.checkImports
	a.cfg.checkImports = true
	b, err := a.buildLocked(context.WithoutCancel(ctx))
	a.cfg.checkImports = prev
	a.mu.Unlock()
	if b != nil && b.e != nil {
		defer b.e.Close(ctx)
	}
	if err != nil {
		return err
	}
	var missing []string
	imports.RLock()
	for _, n := range calledImports(b.manifest) {
		if _, ok := imports.m[n]; !ok {
			missing = append(missing, n)
		}
	}
	imports.RUnlock()
	if len(missing) > 0 {
		return fmt.Errorf("embed: the markup calls %s, which the generated registry doesn't hold: run `vuka generate imports` and rebuild", strings.Join(missing, ", "))
	}
	return nil
}

// callByName is Call without the request's wrapping, for tests.
func (b *bridge) callByName(name string, args []any) (any, error) {
	r, err := b.Call(context.Background(), host.CallRequest{Name: name, Args: args})
	return r.Value, err
}

// callMethod runs a computed method: the struct of the component the
// markup is of is built from its state (a props-only component's: its
// props), and the method called on it.
func (b *bridge) callMethod(ctx context.Context, req host.CallRequest) (host.CallResult, error) {
	s := b.stateless[req.Component]
	if s == nil {
		s = b.schemas[req.Component]
	}
	if s == nil {
		return host.CallResult{}, &host.Error{Code: "unknown_component", Message: "no component " + req.Component}
	}
	m, ok := s.computed[req.Name]
	if !ok {
		return host.CallResult{}, &host.Error{Code: "unknown_function", Message: fmt.Sprintf("%s has no method %s that returns a value", s.name, req.Name)}
	}
	pv, err := s.hydrate(req.State, func(t reflect.Type) (reflect.Value, error) { return b.dep(ctx, t) })
	if err != nil {
		return host.CallResult{}, callErr(req.Name, err.Error())
	}
	v, err := invoke(s.name+"."+m.Name, withContext(ctx, pv.MethodByName(m.Name)), req.Args)
	if err != nil {
		return host.CallResult{}, err
	}
	for _, st := range req.Then {
		if v, err = step(v, st); err != nil {
			return host.CallResult{}, err
		}
	}
	data, err := toData(v)
	if err != nil {
		return host.CallResult{}, callErr(req.Name, err.Error())
	}
	return host.CallResult{Value: data}, nil
}

var contextType = reflect.TypeFor[context.Context]()

// withContext is a method whose first parameter is the request's context, as
// one markup calls without it: a part's method, func(ctx) (V, error), is
// called by the engine with no arguments.
func withContext(ctx context.Context, fn reflect.Value) reflect.Value {
	t := fn.Type()
	if t.NumIn() == 0 || t.In(0) != contextType {
		return fn
	}
	in := make([]reflect.Type, 0, t.NumIn()-1)
	for i := 1; i < t.NumIn(); i++ {
		in = append(in, t.In(i))
	}
	out := make([]reflect.Type, t.NumOut())
	for i := range out {
		out[i] = t.Out(i)
	}
	return reflect.MakeFunc(reflect.FuncOf(in, out, t.IsVariadic()), func(args []reflect.Value) []reflect.Value {
		all := append([]reflect.Value{reflect.ValueOf(ctx)}, args...)
		if t.IsVariadic() {
			return fn.CallSlice(all)
		}
		return fn.Call(all)
	})
}
