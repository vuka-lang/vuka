package vuka

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unsafe"
)

// Form is a form the engine keeps, as full vuka's form struct is: a
// struct F whose exported fields are the values the visitor edits, with
// the tags a Go form's fields carry. The page holds it as an exported
// field and renders it with <form for={Signup}> or <ui.Form for={Signup}>:
// vuka binds the controls, checks the rules as the visitor goes and on
// submit, shows the errors and summary, and calls the submit handler only
// once every check passed.
//
//	type SignupForm struct {
//		Name  string `label:"Full name" validate:"required,max=80"`
//		Email string `validate:"required,email" help:"We'll send a link"`
//		Plan  string `input:"radio" validate:"required"`
//		Agree bool   `label:"I accept the terms" validate:"required"`
//	}
//
//	func (f *SignupForm) PlanChoices(ctx context.Context) ([]vuka.Choice, error)
//
//	type Join struct {
//		vuka.Component
//		Signup vuka.Form[SignupForm]
//	}
//
//	func (p *Join) Save(ctx context.Context, f SignupForm) error
//
// A field's name is its form: tag, else its json tag's name, else its Go
// name; the markup names a field by it (for={Signup.Email}). A plain
// string, number or slice must be filled, a pointer field may stay empty
// (nil), a bool is a checkbox. The tags are label, help, placeholder,
// input (the control: textarea, radio, password, email, numeric, …),
// autocomplete, validate (required, min, max, len, oneof, email),
// msg (rule=message, comma separated) and depends (the fields its choices
// follow). A method <Field>Choices(ctx, deps…) ([]Choice, error) gives
// the field's options, asked with the form's current values as its
// receiver; Init(ctx, deps…) error sets the values a new form starts with.
//
// The submit handler takes the checked values as its last argument. It
// returns vuka.Invalid (or f.Fail) to show errors, a navigation with
// PushNavigate to redirect, and on success the form empties unless the
// handler called Load or the markup says keep.
type Form[F any] struct {
	// V is the form's values: what the visitor edited, as the engine
	// last held them.
	V F

	st    FormStatus
	op    string
	reset bool
}

// FormStatus is how the engine says a form stands, read-only: what a Go
// form's FormState reports.
type FormStatus struct {
	// Dirty: some field differs from the values loaded, or first rendered.
	Dirty bool
	// Changed and Touched are the fields that differ and the ones the
	// visitor used.
	Changed []string
	Touched []string
	// Errors are the messages the form shows, by field ("" for its own).
	Errors map[string]string
	// Valid: the form's last check found nothing wrong.
	Valid     bool
	Submitted bool
	// Saved: the last submit succeeded, in the last 2 seconds.
	Saved bool
}

// Choice is one option of a field: its value, its label (the value when
// empty) and the <optgroup> it goes under.
type Choice struct {
	Value string
	Label string
	Group string
}

// Values are the form's values.
func (f *Form[F]) Values() F { return f.V }

// Status is how the form stands.
func (f *Form[F]) Status() FormStatus { return f.st }

// Dirty reports whether some field differs from the loaded values.
func (f *Form[F]) Dirty() bool { return f.st.Dirty }

// Valid reports whether the form's last check found nothing wrong.
func (f *Form[F]) Valid() bool { return f.st.Valid }

// Submitted reports whether the form was submitted.
func (f *Form[F]) Submitted() bool { return f.st.Submitted }

// Saved reports whether the last submit succeeded, in the last 2 seconds.
func (f *Form[F]) Saved() bool { return f.st.Saved }

// Changed reports whether the field differs from the loaded values; the
// field is named by a pointer into V (&p.Signup.V.Email) or its name.
func (f *Form[F]) Changed(field any) bool { return contains(f.st.Changed, f.Name(field)) }

// Touched reports whether the visitor used the field.
func (f *Form[F]) Touched(field any) bool { return contains(f.st.Touched, f.Name(field)) }

// ErrorOf is the message the form shows at the field, "" for none.
func (f *Form[F]) ErrorOf(field any) string { return f.st.Errors[f.Name(field)] }

// Load makes v the record the form edits: the values Dirty compares with
// and Reset goes back to; the errors and the used fields start afresh and
// every control takes its value. A form loaded during its submit keeps its
// values on success instead of emptying.
func (f *Form[F]) Load(v F) {
	f.V, f.op, f.reset = v, "load", false
}

// Reset puts the loaded values back and clears the errors.
func (f *Form[F]) Reset() {
	f.op, f.reset = "reset", true
}

// Fail is an error for the submit handler to return: msg shows in the
// form's summary.
func (f *Form[F]) Fail(msg string) error { return Invalid{}.Field("", msg) }

// Name is a field's name in the form: the name itself, or the name of
// the field a pointer into V points at. It panics for a pointer to no
// field, as a misspelt name would be refused at the build.
func (f *Form[F]) Name(field any) string {
	if s, ok := field.(string); ok {
		return s
	}
	spec := formSpecOf(reflect.TypeFor[F]())
	if spec != nil {
		base := uintptr(unsafe.Pointer(&f.V))
		if p := reflect.ValueOf(field); p.Kind() == reflect.Ptr {
			if off := uintptr(p.UnsafePointer()) - base; off < reflect.TypeFor[F]().Size() {
				for _, ff := range spec.fields {
					if ff.offset == off {
						return ff.name
					}
				}
			}
		}
	}
	panic(fmt.Sprintf("vuka: %T isn't a field of the form %s: name it by a pointer into its values, &page.Form.V.Field, or by its name", field, reflect.TypeFor[F]()))
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// formField is how the bridge reaches a Form without its type parameter.
type formField interface {
	formValue() reflect.Value // the values' struct, addressable
	formStatus(map[string]any)
	formOp() (op string, reset bool)
	formDone()
}

func (f *Form[F]) formValue() reflect.Value { return reflect.ValueOf(&f.V).Elem() }
func (f *Form[F]) formOp() (string, bool)   { return f.op, f.reset }
func (f *Form[F]) formDone()                { f.op, f.reset = "", false }

func (f *Form[F]) formStatus(m map[string]any) {
	s := FormStatus{}
	s.Dirty, _ = m["dirty"].(bool)
	s.Valid, _ = m["valid"].(bool)
	s.Submitted, _ = m["submitted"].(bool)
	s.Saved, _ = m["saved"].(bool)
	s.Changed = strs(m["changed"])
	s.Touched = strs(m["touched"])
	if errs, ok := m["errors"].(map[string]any); ok {
		s.Errors = map[string]string{}
		for k, v := range errs {
			s.Errors[k], _ = v.(string)
		}
	}
	f.st = s
}

func strs(v any) []string {
	l, _ := v.([]any)
	var out []string
	for _, x := range l {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// formSpec is a form struct F resolved once: its fields as the manifest
// declares them and the methods the bridge calls.
type formSpec struct {
	typ     reflect.Type
	name    string
	fields  []*formFieldSpec
	choices map[string]reflect.Method // by field name: <Field>Choices
	cleans  map[string]reflect.Method // by field name: Clean<Field>
	clean   *reflect.Method           // Clean
	init    *reflect.Method
	files   bool // some field is a File
}

type formFieldSpec struct {
	name   string // the form's name for it
	goName string
	idx    []int
	offset uintptr

	kind     string // string, int, float, bool, list
	optional bool

	label, help, placeholder, widget, autocomplete, validate string
	msg                                                      map[string]string
	depends                                                  []string
	dynamic                                                  bool      // its choices come from <Field>Choices
	clean                                                    bool      // Clean<Field> checks it
	rows                                                     *formSpec // a rows field's row struct
	min, max                                                 int
	group, groupLabel                                        string // the struct field of fields this one is in
	accept                                                   string
	maxSize                                                  int64 // a file field's largest size, bytes
}

var formSpecs sync.Map // reflect.Type of F → *formSpec

func formSpecOf(t reflect.Type) *formSpec {
	if v, ok := formSpecs.Load(t); ok {
		return v.(*formSpec)
	}
	return nil
}

// buildFormSpec reads the struct F's fields and methods.
func buildFormSpec(t reflect.Type) (*formSpec, error) {
	if v, ok := formSpecs.Load(t); ok {
		return v.(*formSpec), nil
	}
	if t.Kind() != reflect.Struct || t.Name() == "" {
		return nil, fmt.Errorf("a form is a named struct, not %s", t)
	}
	spec := &formSpec{typ: t, name: t.Name(), choices: map[string]reflect.Method{}, cleans: map[string]reflect.Method{}}
	seen := map[string]string{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() || f.Tag.Get("form") == "-" || f.Tag.Get("vuka") == "-" {
			continue
		}
		ffs, err := formFieldsOf(f)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", t.Name(), f.Name, err)
		}
		for _, ff := range ffs {
			if other, dup := seen[strings.ToLower(ff.name)]; dup {
				return nil, fmt.Errorf("%s.%s and %s are one name to a form (%s): rename one with a form:\"…\" tag", t.Name(), f.Name, other, ff.name)
			}
			seen[strings.ToLower(ff.name)] = f.Name
			spec.fields = append(spec.fields, ff)
		}
	}
	for _, ff := range spec.fields {
		if ff.kind == "file" {
			spec.files = true
		}
	}
	if len(spec.fields) == 0 {
		return nil, fmt.Errorf("%s has no exported fields: a form's fields are the values the visitor edits", t.Name())
	}
	pt := reflect.PointerTo(t)
	byGo := map[string]*formFieldSpec{}
	byName := map[string]*formFieldSpec{}
	var names []string
	for _, ff := range spec.fields {
		byGo[ff.goName] = ff
		byName[ff.name] = ff
		names = append(names, ff.name)
	}
	for _, ff := range spec.fields {
		for i, d := range ff.depends {
			switch {
			case byName[d] != nil && d != ff.name:
			case byGo[d] != nil && byGo[d] != ff:
				ff.depends[i] = byGo[d].name
			default:
				return nil, fmt.Errorf("%s.%s depends on %q, which is no other field of the form%s", t.Name(), ff.goName, d, didYouMean(d, names))
			}
		}
	}
	for i := 0; i < pt.NumMethod(); i++ {
		m := pt.Method(i)
		switch {
		case m.Name == "Init":
			mm := m
			spec.init = &mm
		case m.Name == "Clean":
			if err := checkCleanMethod(m); err != nil {
				return nil, fmt.Errorf("%s.Clean: %w", t.Name(), err)
			}
			mm := m
			spec.clean = &mm
		case strings.HasPrefix(m.Name, "Clean") && len(m.Name) > len("Clean"):
			ff := byGo[strings.TrimPrefix(m.Name, "Clean")]
			if ff == nil {
				return nil, fmt.Errorf("%s.%s checks a field %s hasn't%s", t.Name(), m.Name, t.Name(), didYouMean(strings.TrimPrefix(m.Name, "Clean"), goNames(spec.fields)))
			}
			if err := checkCleanMethod(m); err != nil {
				return nil, fmt.Errorf("%s.%s: %w", t.Name(), m.Name, err)
			}
			ff.clean = true
			spec.cleans[ff.name] = m
		case strings.HasSuffix(m.Name, "Choices") && len(m.Name) > len("Choices"):
			ff := byGo[strings.TrimSuffix(m.Name, "Choices")]
			if ff == nil {
				return nil, fmt.Errorf("%s.%s gives the choices of a field %s hasn't%s", t.Name(), m.Name, t.Name(), didYouMean(strings.TrimSuffix(m.Name, "Choices"), names))
			}
			if err := checkChoicesMethod(m); err != nil {
				return nil, fmt.Errorf("%s.%s: %w", t.Name(), m.Name, err)
			}
			if ff.kind == "bool" {
				return nil, fmt.Errorf("%s.%s: a bool field has no choices: it is a checkbox", t.Name(), m.Name)
			}
			ff.dynamic = true
			spec.choices[ff.name] = m
		}
	}
	if spec.init != nil {
		if err := checkInitMethod(*spec.init); err != nil {
			return nil, fmt.Errorf("%s.Init: %w", t.Name(), err)
		}
	}
	actual, _ := formSpecs.LoadOrStore(t, spec)
	return actual.(*formSpec), nil
}

var choiceSlice = reflect.TypeFor[[]Choice]()

func checkChoicesMethod(m reflect.Method) error {
	t := m.Type
	if t.NumOut() != 2 || t.Out(0) != choiceSlice || !t.Out(1).Implements(errType) {
		return fmt.Errorf("returns %d values: a choices method is func(ctx, deps…) ([]vuka.Choice, error)", t.NumOut())
	}
	return checkLeadingCtx(t)
}

func goNames(fs []*formFieldSpec) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.goName
	}
	return out
}

func checkCleanMethod(m reflect.Method) error {
	t := m.Type
	if t.NumOut() != 1 || !t.Out(0).Implements(errType) {
		return fmt.Errorf("a Clean method is func(ctx, deps…) error")
	}
	return checkLeadingCtx(t)
}

func checkInitMethod(m reflect.Method) error {
	t := m.Type
	if t.NumOut() != 1 || !t.Out(0).Implements(errType) {
		return fmt.Errorf("an Init method is func(ctx, deps…) error")
	}
	return checkLeadingCtx(t)
}

func checkLeadingCtx(t reflect.Type) error {
	if t.NumIn() < 2 || t.In(1) != ctxType {
		return fmt.Errorf("takes a context first")
	}
	for i := 2; i < t.NumIn(); i++ {
		if !injectable(t.In(i)) {
			return fmt.Errorf("parameter %s: after the context come dependencies (pointers or interfaces)", t.In(i))
		}
	}
	return nil
}

// formFieldsOf are the fields a struct field makes: one, or, for a struct
// of fields (an address), a group's, each named by its group and its own
// name, Address_Street.
func formFieldsOf(f reflect.StructField) ([]*formFieldSpec, error) {
	t := f.Type
	if t.Kind() != reflect.Struct || t == timeType || t.Name() == "FormFile" {
		ff, err := formFieldOf(f)
		if err != nil {
			return nil, err
		}
		return []*formFieldSpec{ff}, nil
	}
	group := f.Tag.Get("form")
	if group == "" {
		group, _, _ = strings.Cut(f.Tag.Get("json"), ",")
	}
	if group == "" || group == "-" {
		group = f.Name
	}
	if !validFormName(group) {
		return nil, fmt.Errorf("%q isn't a group's name: letters, digits and _, from a letter", group)
	}
	var out []*formFieldSpec
	for i := 0; i < t.NumField(); i++ {
		in := t.Field(i)
		if !in.IsExported() || in.Tag.Get("form") == "-" || in.Tag.Get("vuka") == "-" {
			continue
		}
		if in.Type.Kind() == reflect.Struct && in.Type != timeType && in.Type.Name() != "FormFile" {
			return nil, fmt.Errorf("%s.%s: a group holds no group", t.Name(), in.Name)
		}
		ff, err := formFieldOf(in)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", t.Name(), in.Name, err)
		}
		if ff.rows != nil {
			return nil, fmt.Errorf("%s.%s: a group holds no formset", t.Name(), in.Name)
		}
		if ff.label == "" {
			ff.label = wordsOf(in.Name)
		}
		ff.name, ff.goName = group+"_"+ff.name, f.Name+in.Name
		ff.idx = append(append([]int{}, f.Index...), in.Index...)
		ff.offset += f.Offset
		ff.group, ff.groupLabel = group, f.Tag.Get("label")
		out = append(out, ff)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s has no exported fields", t.Name())
	}
	return out, nil
}

// wordsOf is a Go name in words: FullName is "Full name".
func wordsOf(name string) string {
	var b strings.Builder
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteByte(' ')
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func formFieldOf(f reflect.StructField) (*formFieldSpec, error) {
	ff := &formFieldSpec{goName: f.Name, idx: f.Index, offset: f.Offset}
	ff.name = f.Tag.Get("form")
	if ff.name == "" {
		ff.name, _, _ = strings.Cut(f.Tag.Get("json"), ",")
	}
	if ff.name == "" || ff.name == "-" {
		ff.name = f.Name
	}
	if !validFormName(ff.name) {
		return nil, fmt.Errorf("%q isn't a field's name: letters, digits and _, from a letter", ff.name)
	}
	t := f.Type
	if t.Kind() == reflect.Ptr {
		ff.optional = true
		t = t.Elem()
	}
	if t == timeType {
		ff.kind = "date"
		return ff, formTags(ff, f.Tag)
	}
	if t == fileType {
		if ff.optional {
			return nil, fmt.Errorf("a file field is optional unless it validates required: a File, not a *File")
		}
		ff.kind = "file"
		ff.accept = f.Tag.Get("accept")
		if m := f.Tag.Get("max"); m != "" {
			n, err := parseSize(m)
			if err != nil {
				return nil, fmt.Errorf("max:%q: %w", m, err)
			}
			ff.maxSize = n
		}
		return ff, formTags(ff, f.Tag)
	}
	switch t.Kind() {
	case reflect.String:
		ff.kind = "string"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		ff.kind = "int"
	case reflect.Float32, reflect.Float64:
		ff.kind = "float"
	case reflect.Bool:
		ff.kind = "bool"
		if ff.optional {
			return nil, fmt.Errorf("a bool is never optional: unticked is false")
		}
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Struct && t.Elem() != timeType {
			if ff.optional {
				return nil, fmt.Errorf("rows are optional already: none is an empty formset")
			}
			rs, err := buildRowSpec(t.Elem())
			if err != nil {
				return nil, fmt.Errorf("rows of %s: %w", t.Elem().Name(), err)
			}
			ff.kind, ff.rows = "rows", rs
			for _, lim := range []struct {
				tag string
				to  *int
			}{{"min", &ff.min}, {"max", &ff.max}} {
				if v := f.Tag.Get(lim.tag); v != "" {
					n, err := strconv.Atoi(v)
					if err != nil || n < 0 {
						return nil, fmt.Errorf("%s:%q: how many rows, a whole number", lim.tag, v)
					}
					*lim.to = n
				}
			}
			return ff, formTags(ff, f.Tag)
		}
		if t.Elem().Kind() != reflect.String {
			return nil, fmt.Errorf("a %s field isn't one a form takes: strings, numbers, bools, []string and a slice of row structs (a formset)", f.Type)
		}
		ff.kind = "list"
		if ff.optional {
			return nil, fmt.Errorf("a list is optional already: none chosen is empty")
		}
	default:
		return nil, fmt.Errorf("a %s field isn't one a form takes: strings, numbers, bools and []string", f.Type)
	}
	return ff, formTags(ff, f.Tag)
}

var timeType = reflect.TypeFor[time.Time]()

// formTags reads the tags a form's field carries.
func formTags(ff *formFieldSpec, tag reflect.StructTag) error {
	ff.label, ff.help, ff.placeholder = tag.Get("label"), tag.Get("help"), tag.Get("placeholder")
	ff.widget, ff.autocomplete, ff.validate = tag.Get("input"), tag.Get("autocomplete"), tag.Get("validate")
	if m := tag.Get("msg"); m != "" {
		ff.msg = parseMsg(m)
	}
	if d := tag.Get("depends"); d != "" {
		ff.depends = strings.Split(strings.ReplaceAll(d, " ", ""), ",")
	}
	return nil
}

func validFormName(s string) bool {
	for i, r := range s {
		switch {
		case r == '_', r < 0x80 && unicode.IsLetter(r):
		case i > 0 && r < 0x80 && unicode.IsDigit(r):
		default:
			return false
		}
	}
	return s != "" && s[0] != '_'
}

// parseMsg reads a msg: tag: rule=message pairs separated by commas; a
// comma ends a message only when the next rule's name= follows it, and \,
// and \\ write a comma and a backslash of the message's own.
func parseMsg(s string) map[string]string {
	out := map[string]string{}
	var cur strings.Builder
	rule := ""
	flush := func() {
		if rule != "" {
			out[rule] = cur.String()
		}
		cur.Reset()
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '\\' && i+1 < len(rs) && (rs[i+1] == ',' || rs[i+1] == '\\'):
			cur.WriteRune(rs[i+1])
			i++
		case c == ',' && nextRule(rs[i+1:]):
			flush()
			rule = ""
		case rule == "" && c == '=':
			rule = cur.String()
			cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	flush()
	return out
}

// nextRule reports whether rs starts with a rule's name and =.
func nextRule(rs []rune) bool {
	for i, r := range rs {
		switch {
		case r == '=':
			return i > 0
		case r == '_' || r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
		default:
			return false
		}
	}
	return false
}

// values are the form's values by field name, as JSON values: what the
// engine holds and the submit handler's argument is made from.
func (s *formSpec) values(v reflect.Value) map[string]any {
	out := make(map[string]any, len(s.fields))
	for _, ff := range s.fields {
		fv := v.FieldByIndex(ff.idx)
		switch ff.kind {
		case "date":
			out[ff.name] = dateText(fv)
		case "rows":
			list := make([]any, fv.Len())
			for i := range list {
				list[i] = ff.rows.values(fv.Index(i))
			}
			out[ff.name] = list
		default:
			out[ff.name] = plainValue(fv)
		}
	}
	return out
}

// set writes the values the engine sent into the struct: a field absent
// keeps its value, a null empties it.
func (s *formSpec) set(v reflect.Value, vals map[string]any) error {
	for _, ff := range s.fields {
		raw, ok := vals[ff.name]
		if !ok {
			continue
		}
		dst := v.FieldByIndex(ff.idx)
		if raw == nil {
			dst.SetZero()
			continue
		}
		if ff.kind == "rows" {
			list, ok := raw.([]any)
			if !ok {
				return fmt.Errorf("%s: rows are a list, not %T", ff.name, raw)
			}
			out := reflect.MakeSlice(dst.Type(), len(list), len(list))
			for i, e := range list {
				m, ok := e.(map[string]any)
				if !ok {
					return fmt.Errorf("%s[%d]: a row is an object, not %T", ff.name, i, e)
				}
				if err := ff.rows.set(out.Index(i), m); err != nil {
					return fmt.Errorf("%s[%d]: %w", ff.name, i, err)
				}
			}
			dst.Set(out)
			continue
		}
		if ff.kind == "date" {
			if err := setDate(dst, raw); err != nil {
				return fmt.Errorf("%s: %w", ff.name, err)
			}
			continue
		}
		if err := setPlain(dst, raw); err != nil {
			return fmt.Errorf("%s: %w", ff.name, err)
		}
	}
	return nil
}

// declaration is the form's declaration in the manifest.
func (s *formSpec) declaration(validated bool, probe map[string]string) map[string]any {
	decl := map[string]any{"type": s.name, "fields": s.fieldDecls(probe)}
	if s.clean != nil || validated {
		decl["clean"] = true
	}
	return decl
}

// fieldDecls are the form's fields as the manifest declares them.
func (s *formSpec) fieldDecls(probe map[string]string) []any {
	fields := make([]any, 0, len(s.fields))
	for _, ff := range s.fields {
		d := map[string]any{"name": ff.name, "kind": ff.kind}
		put := func(k, v string) {
			if v != "" {
				d[k] = v
			}
		}
		if ff.optional {
			d["optional"] = true
		}
		put("label", ff.label)
		put("help", ff.help)
		put("placeholder", ff.placeholder)
		put("widget", ff.widget)
		put("autocomplete", ff.autocomplete)
		put("validate", ff.validate)
		msg := ff.msg
		if m, ok := probe[ff.name]; ok && !ff.optional && ff.kind != "bool" && ff.kind != "list" && ff.msg["required"] == "" {
			msg = map[string]string{}
			for k, v := range ff.msg {
				msg[k] = v
			}
			msg["required"] = m
		}
		if len(msg) > 0 {
			d["msg"] = msg
		}
		if ff.dynamic {
			d["choices_call"] = true
		}
		if len(ff.depends) > 0 {
			d["depends"] = ff.depends
		}
		if ff.clean {
			d["clean"] = true
		}
		if ff.group != "" {
			d["group"] = ff.group
			put("group_label", ff.groupLabel)
		}
		if ff.rows != nil {
			d["rows"] = ff.rows.fieldDecls(nil)
			if ff.min > 0 {
				d["min"] = ff.min
			}
			if ff.max > 0 {
				d["max"] = ff.max
			}
		}
		if ff.accept != "" {
			d["accept"] = ff.accept
		}
		if ff.maxSize > 0 {
			d["max_size"] = ff.maxSize
		}
		fields = append(fields, d)
	}
	return fields
}

// buildRowSpec reads the struct of a formset's rows: its exported fields,
// as a form's, with no methods of its own.
func buildRowSpec(t reflect.Type) (*formSpec, error) {
	spec := &formSpec{typ: t, name: t.Name(), choices: map[string]reflect.Method{}, cleans: map[string]reflect.Method{}}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() || f.Tag.Get("form") == "-" || f.Tag.Get("vuka") == "-" {
			continue
		}
		ff, err := formFieldOf(f)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", t.Name(), f.Name, err)
		}
		if ff.kind == "rows" {
			return nil, fmt.Errorf("%s.%s: a row holds no formset", t.Name(), f.Name)
		}
		spec.fields = append(spec.fields, ff)
	}
	if len(spec.fields) == 0 {
		return nil, fmt.Errorf("%s has no exported fields", t.Name())
	}
	return spec, nil
}

// callMethod runs one of the form's methods on a form holding values,
// with the call's context and the dependencies the method takes.
func (b *bridge) callFormMethod(ctx context.Context, m reflect.Method, recv reflect.Value, extra ...reflect.Value) ([]reflect.Value, error) {
	args := make([]reflect.Value, 2, m.Type.NumIn()+len(extra))
	args[0], args[1] = recv, reflect.ValueOf(ctx)
	for i := 2; i < m.Type.NumIn(); i++ {
		v, err := b.dep(ctx, m.Type.In(i))
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	return m.Func.Call(append(args, extra...)), nil
}

// LoadFrom makes a record the one the form edits: the form's fields take
// the record's of the same Go name and the same kind of value (a pointer
// stands for its value), as Load does with a form's own struct.
func (f *Form[F]) LoadFrom(record any) {
	copyShared(reflect.ValueOf(&f.V).Elem(), reflect.ValueOf(record), formSpecOf(reflect.TypeFor[F]()))
	f.op, f.reset = "load", false
}

// Apply writes a submitted form's fields into a record (a pointer to a
// struct): the ones the form declares, by Go name, and only where the
// record holds the same kind of value; a pointer takes nil for an empty
// field. It returns the Go names it set, the columns to save.
func Apply[F any](f F, record any) []string {
	spec := formSpecOf(reflect.TypeFor[F]())
	dst := reflect.ValueOf(record)
	if spec == nil || dst.Kind() != reflect.Ptr || dst.Elem().Kind() != reflect.Struct {
		return nil
	}
	return copyShared(dst.Elem(), reflect.ValueOf(f), &formSpec{fields: spec.fields})
}

// copyShared copies the fields of src named by spec into dst's fields of
// the same Go name; it returns the names it copied.
func copyShared(dst, src reflect.Value, spec *formSpec) []string {
	for src.Kind() == reflect.Ptr {
		if src.IsNil() {
			return nil
		}
		src = src.Elem()
	}
	if src.Kind() != reflect.Struct || spec == nil {
		return nil
	}
	var set []string
	for _, ff := range spec.fields {
		var from, to reflect.Value
		if dst.Type() == src.Type() {
			from, to = src.FieldByName(ff.goName), dst.FieldByName(ff.goName)
		} else if isFormStruct(dst.Type(), spec) {
			from, to = src.FieldByName(ff.goName), dst.FieldByIndex(ff.idx)
		} else {
			from, to = src.FieldByIndex(ff.idx), dst.FieldByName(ff.goName)
		}
		if !from.IsValid() || !to.IsValid() || !to.CanSet() {
			continue
		}
		if assign(to, from) {
			set = append(set, ff.goName)
		}
	}
	return set
}

func isFormStruct(t reflect.Type, spec *formSpec) bool { return spec.typ != nil && t == spec.typ }

// assign copies one value across when both hold the same kind of value:
// a pointer stands for the value it points at.
func assign(to, from reflect.Value) bool {
	switch {
	case from.Type() == to.Type():
		to.Set(from)
	case from.Kind() == reflect.Ptr && from.Type().Elem() == to.Type():
		if from.IsNil() {
			to.SetZero()
		} else {
			to.Set(from.Elem())
		}
	case to.Kind() == reflect.Ptr && to.Type().Elem() == from.Type():
		v := reflect.New(from.Type())
		v.Elem().Set(from)
		if from.IsZero() {
			to.SetZero()
		} else {
			to.Set(v)
		}
	default:
		return false
	}
	return true
}

// Errorf is the error a Clean method returns for what its form's values
// get wrong: its message shows at the field a Clean<Field> checks, or in
// the form's summary for Clean's own. Any other error a Clean method
// returns is a failure to check, not a message for the visitor.
func Errorf(format string, args ...any) error {
	if len(args) > 0 {
		format = fmt.Sprintf(format, args...)
	}
	return Invalid{"": {format}}
}

type formLiveKey struct{}

// FormLive reports whether a Clean method runs while the visitor is still
// typing in the form, rather than on its submit, as forms.Live does: a
// check that is slow or reaches outside returns nil early when it is, and
// its error shows on submit.
func FormLive(ctx context.Context) bool {
	v, _ := ctx.Value(formLiveKey{}).(bool)
	return v
}

// FormValidator checks a form's values with a host framework's own
// validation, as the form's own Clean: Handles says which form structs the
// framework validates, Validate checks one (a pointer to the struct, its
// fields set) and answers its errors by field name, "" for the form's.
type FormValidator interface {
	Handles(t reflect.Type) bool
	Validate(ctx context.Context, form any) (Invalid, error)
}

// FormValidation has every form the validator handles checked by it, once
// the form's own rules and Clean methods have passed.
func FormValidation(v FormValidator) Option {
	return func(c *config) error {
		c.formValidator = v
		return nil
	}
}

// dateText is a date field's value as the engine holds it: the day, or the
// day and the time to the minute; null when empty.
func dateText(v reflect.Value) any {
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	t := v.Interface().(time.Time)
	switch {
	case t.IsZero():
		return nil
	case t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0:
		return t.Format(time.DateOnly)
	}
	return t.Format("2006-01-02T15:04")
}

// setDate reads a date field's text, in the layouts the engine writes it
// in and an RFC 3339 time.
func setDate(dst reflect.Value, raw any) error {
	s, ok := raw.(string)
	if !ok {
		return fmt.Errorf("a date is text, not %T", raw)
	}
	var t time.Time
	if s != "" {
		var err error
		for _, layout := range []string{time.DateOnly, "2006-01-02T15:04", "2006-01-02T15:04:05", time.RFC3339, "15:04"} {
			if t, err = time.Parse(layout, s); err == nil {
				break
			}
		}
		if err != nil {
			return fmt.Errorf("%q isn't a date: 2026-12-08, 2026-12-08T14:30 or an RFC 3339 time", s)
		}
	}
	if dst.Kind() == reflect.Ptr {
		if s == "" {
			dst.SetZero()
			return nil
		}
		dst.Set(reflect.ValueOf(&t))
		return nil
	}
	dst.Set(reflect.ValueOf(t))
	return nil
}

// plainValue is a field's value as the engine holds it: a string, a number,
// a bool, a list of strings, or nil for an empty pointer.
func plainValue(v reflect.Value) any {
	if v.Type() == fileType {
		f := v.Interface().(FormFile)
		if f.Empty() {
			return nil
		}
		return map[string]any{"name": f.Name, "size": float64(f.Size), "type": f.Type}
	}
	switch v.Kind() {
	case reflect.Ptr:
		if v.IsNil() {
			return nil
		}
		return plainValue(v.Elem())
	case reflect.String:
		return v.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(v.Uint())
	case reflect.Float32, reflect.Float64:
		return v.Float()
	case reflect.Bool:
		return v.Bool()
	case reflect.Slice:
		if v.IsNil() {
			return nil
		}
		out := make([]any, v.Len())
		for i := range out {
			out[i] = v.Index(i).String()
		}
		return out
	}
	return jsonValue(v.Interface())
}

// setPlain writes a value the engine sent into a field.
func setPlain(dst reflect.Value, raw any) error {
	if dst.Type() == fileType {
		m, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("a file is {name, size, type}, not %T", raw)
		}
		f := FormFile{}
		f.Name, _ = m["name"].(string)
		f.Type, _ = m["type"].(string)
		f.ref, _ = m["ref"].(string)
		if n, ok := m["size"].(float64); ok {
			f.Size = int64(n)
		}
		dst.Set(reflect.ValueOf(f))
		return nil
	}
	switch dst.Kind() {
	case reflect.Ptr:
		nv := reflect.New(dst.Type().Elem())
		if err := setPlain(nv.Elem(), raw); err != nil {
			return err
		}
		dst.Set(nv)
		return nil
	case reflect.String:
		if s, ok := raw.(string); ok {
			dst.SetString(s)
			return nil
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if f, ok := raw.(float64); ok && f == math.Trunc(f) && !dst.OverflowInt(int64(f)) {
			dst.SetInt(int64(f))
			return nil
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if f, ok := raw.(float64); ok && f == math.Trunc(f) && f >= 0 && !dst.OverflowUint(uint64(f)) {
			dst.SetUint(uint64(f))
			return nil
		}
	case reflect.Float32, reflect.Float64:
		if f, ok := raw.(float64); ok {
			dst.SetFloat(f)
			return nil
		}
	case reflect.Bool:
		if b, ok := raw.(bool); ok {
			dst.SetBool(b)
			return nil
		}
	case reflect.Slice:
		if l, ok := raw.([]any); ok {
			out := reflect.MakeSlice(dst.Type(), len(l), len(l))
			for i, e := range l {
				s, ok := e.(string)
				if !ok {
					return fmt.Errorf("[%d] is %T, not a string", i, e)
				}
				out.Index(i).SetString(s)
			}
			dst.Set(out)
			return nil
		}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	nv := reflect.New(dst.Type())
	if err := json.Unmarshal(b, nv.Interface()); err != nil {
		return err
	}
	dst.Set(nv.Elem())
	return nil
}
