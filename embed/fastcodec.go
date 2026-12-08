package vuka

import (
	"encoding"
	"encoding/json"
	"fmt"
	"hash/maphash"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"
)

// The codec of the state a call leaves: for a field's type, a fingerprint
// of its value (what tells the bridge a call changed the field) and the
// value as the engine holds it, JSON's canonical types, built without the
// text of JSON between. A type with a JSON form of its own (a Marshaler, a
// tag option the codec doesn't read, an embedded struct, an interface) has
// none, and its field takes the JSON path: its fingerprint is its JSON's.
//
// A fingerprint is a hash of the value's contents: two values with different
// JSON have different ones (but for a collision of 64 bits); two with the
// same JSON may have different ones (padding, a float's sign of zero, an
// unexported member), which costs a field sent again, never one missed.

var (
	fpSeed        = maphash.MakeSeed()
	textMarshaler = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
)

// codec is the fast form of one type's reads.
type codec struct {
	hash func(p unsafe.Pointer) uint64
	enc  func(p unsafe.Pointer) any
	dec  func(p unsafe.Pointer, v any) error // writes JSON's canonical value into the memory, a value of another shape an error
	flat bool                                // its memory is its content: pointer-free, no padding
	size uintptr
}

var codecs sync.Map // reflect.Type -> *codec; a typed nil is a type with none

// codecOf is t's codec, nil when it has none.
func codecOf(t reflect.Type) *codec {
	if c, ok := codecs.Load(t); ok {
		return c.(*codec)
	}
	c := buildCodec(t, map[reflect.Type]bool{})
	if c != nil {
		c.dec = buildDec(t, map[reflect.Type]bool{})
	}
	codecs.Store(t, c)
	return c
}

func mixfp(h, x uint64) uint64 {
	h ^= x + 0x9e3779b97f4a7c15 + h<<6 + h>>2
	h *= 0xff51afd7ed558ccd
	return h ^ h>>33
}

func flatHash(size uintptr) func(p unsafe.Pointer) uint64 {
	return func(p unsafe.Pointer) uint64 { return maphash.Bytes(fpSeed, unsafe.Slice((*byte)(p), size)) }
}

func hasJSONForm(t reflect.Type) bool {
	return t.Implements(jsonMarshaler) || reflect.PointerTo(t).Implements(jsonMarshaler) ||
		t.Implements(textMarshaler) || reflect.PointerTo(t).Implements(textMarshaler)
}

func buildCodec(t reflect.Type, seen map[reflect.Type]bool) *codec {
	if hasJSONForm(t) || seen[t] {
		return nil
	}
	size := t.Size()
	flat := func(enc func(unsafe.Pointer) any) *codec {
		return &codec{hash: flatHash(size), enc: enc, flat: true, size: size}
	}
	switch t.Kind() {
	case reflect.Bool:
		return flat(func(p unsafe.Pointer) any { return *(*bool)(p) })
	case reflect.Int:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*int)(p))) })
	case reflect.Int8:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*int8)(p))) })
	case reflect.Int16:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*int16)(p))) })
	case reflect.Int32:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*int32)(p))) })
	case reflect.Int64:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*int64)(p))) })
	case reflect.Uint:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*uint)(p))) })
	case reflect.Uint8:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*uint8)(p))) })
	case reflect.Uint16:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*uint16)(p))) })
	case reflect.Uint32:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*uint32)(p))) })
	case reflect.Uint64:
		return flat(func(p unsafe.Pointer) any { return numAny(float64(*(*uint64)(p))) })
	case reflect.Float64:
		return flat(func(p unsafe.Pointer) any { return finite(*(*float64)(p)) })
	case reflect.Float32:
		return flat(func(p unsafe.Pointer) any {
			f := *(*float32)(p)
			if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
				return jsonValue(f)
			}
			v, _ := strconv.ParseFloat(strconv.FormatFloat(float64(f), 'g', -1, 32), 64)
			return v
		})
	case reflect.String:
		return &codec{
			hash: func(p unsafe.Pointer) uint64 { return maphash.String(fpSeed, *(*string)(p)) },
			enc: func(p unsafe.Pointer) any {
				s := *(*string)(p)
				if utf8.ValidString(s) {
					return s
				}
				return jsonValue(s)
			},
		}
	case reflect.Pointer:
		seen[t] = true
		defer delete(seen, t)
		e := buildCodec(t.Elem(), seen)
		if e == nil {
			return nil
		}
		return &codec{
			hash: func(p unsafe.Pointer) uint64 {
				q := *(*unsafe.Pointer)(p)
				if q == nil {
					return 0x6e696c
				}
				return mixfp(0x707472, e.hash(q))
			},
			enc: func(p unsafe.Pointer) any {
				q := *(*unsafe.Pointer)(p)
				if q == nil {
					return nil
				}
				return e.enc(q)
			},
		}
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return nil // bytes are base64
		}
		seen[t] = true
		defer delete(seen, t)
		e := buildCodec(t.Elem(), seen)
		if e == nil {
			return nil
		}
		es := t.Elem().Size()
		return &codec{
			hash: func(p unsafe.Pointer) uint64 {
				s := (*sliceHdr)(p)
				if s.data == nil {
					return 0x6e696c
				}
				h := mixfp(0x736c, uint64(s.len))
				if e.flat {
					return mixfp(h, maphash.Bytes(fpSeed, unsafe.Slice((*byte)(s.data), uintptr(s.len)*es)))
				}
				for i := 0; i < s.len; i++ {
					h = mixfp(h, e.hash(unsafe.Add(s.data, uintptr(i)*es)))
				}
				return h
			},
			enc: func(p unsafe.Pointer) any {
				s := (*sliceHdr)(p)
				if s.data == nil {
					return nil
				}
				out := make([]any, s.len)
				for i := range out {
					out[i] = e.enc(unsafe.Add(s.data, uintptr(i)*es))
				}
				return out
			},
		}
	case reflect.Array:
		seen[t] = true
		defer delete(seen, t)
		e := buildCodec(t.Elem(), seen)
		if e == nil {
			return nil
		}
		es, n := t.Elem().Size(), t.Len()
		whole := flatHash(uintptr(n) * es)
		c := &codec{
			hash: func(p unsafe.Pointer) uint64 {
				if e.flat {
					return whole(p)
				}
				h := mixfp(0x6172, uint64(n))
				for i := 0; i < n; i++ {
					h = mixfp(h, e.hash(unsafe.Add(p, uintptr(i)*es)))
				}
				return h
			},
			enc: func(p unsafe.Pointer) any {
				out := make([]any, n)
				for i := range out {
					out[i] = e.enc(unsafe.Add(p, uintptr(i)*es))
				}
				return out
			},
		}
		if e.flat {
			c.flat, c.size = true, size
		}
		return c
	case reflect.Map:
		if t.Key().Kind() != reflect.String || hasJSONForm(t.Key()) {
			return nil
		}
		seen[t] = true
		defer delete(seen, t)
		e := buildCodec(t.Elem(), seen)
		if e == nil {
			return nil
		}
		et := t.Elem()
		return &codec{
			hash: func(p unsafe.Pointer) uint64 {
				m := reflect.NewAt(t, p).Elem()
				if m.IsNil() {
					return 0x6e696c
				}
				var sum uint64
				tmp := reflect.New(et)
				for it := m.MapRange(); it.Next(); {
					tmp.Elem().Set(it.Value())
					sum += mixfp(maphash.String(fpSeed, it.Key().String()), e.hash(tmp.UnsafePointer()))
				}
				return mixfp(0x6d70+uint64(m.Len()), sum)
			},
			enc: func(p unsafe.Pointer) any {
				m := reflect.NewAt(t, p).Elem()
				if m.IsNil() {
					return nil
				}
				out := make(map[string]any, m.Len())
				tmp := reflect.New(et)
				for it := m.MapRange(); it.Next(); {
					tmp.Elem().Set(it.Value())
					k := it.Key().String()
					if !utf8.ValidString(k) {
						k = jsonValue(k).(string)
					}
					out[k] = e.enc(tmp.UnsafePointer())
				}
				return out
			},
		}
	case reflect.Struct:
		seen[t] = true
		defer delete(seen, t)
		return buildStruct(t, seen)
	}
	return nil
}

type sliceHdr struct {
	data     unsafe.Pointer
	len, cap int
}

func finite(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return jsonValue(f)
	}
	return f
}

type structField struct {
	name  string
	off   uintptr
	c     *codec
	empty func(p unsafe.Pointer) bool // omitempty: nil for none
}

func buildStruct(t reflect.Type, seen map[reflect.Type]bool) *codec {
	var fs []structField
	names := map[string]bool{}
	flat, off := true, uintptr(0)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Offset != off {
			flat = false
		}
		off = f.Offset + f.Type.Size()
		if !f.IsExported() {
			if f.Anonymous {
				return nil // an embedded struct's members are promoted
			}
			if !isFlatKind(f.Type) {
				flat = false
			}
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			if !isFlatKind(f.Type) {
				flat = false
			}
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous {
			return nil
		}
		var omit bool
		for _, o := range strings.Split(opts, ",") {
			switch o {
			case "":
			case "omitempty":
				omit = true
			default:
				return nil // string, omitzero, …
			}
		}
		if name == "" {
			name = f.Name
		}
		if names[name] {
			return nil
		}
		names[name] = true
		c := buildCodec(f.Type, seen)
		if c == nil {
			return nil
		}
		sf := structField{name: name, off: f.Offset, c: c}
		if omit && f.Type.Kind() != reflect.Struct {
			if sf.empty = emptyOf(f.Type); sf.empty == nil {
				return nil
			}
		}
		if !c.flat {
			flat = false
		}
		fs = append(fs, sf)
	}
	if off != t.Size() {
		flat = false
	}
	c := &codec{
		enc: func(p unsafe.Pointer) any {
			out := make(map[string]any, len(fs))
			for i := range fs {
				f := &fs[i]
				q := unsafe.Add(p, f.off)
				if f.empty != nil && f.empty(q) {
					continue
				}
				out[f.name] = f.c.enc(q)
			}
			return out
		},
	}
	if flat {
		c.flat, c.size = true, t.Size()
		c.hash = flatHash(t.Size())
		return c
	}
	c.hash = func(p unsafe.Pointer) uint64 {
		h := uint64(0x7374)
		for i := range fs {
			h = mixfp(h, fs[i].c.hash(unsafe.Add(p, fs[i].off)))
		}
		return h
	}
	return c
}

// isFlatKind reports whether a type's memory is its content: a scalar, or an
// array of them.
func isFlatKind(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	case reflect.Array:
		return isFlatKind(t.Elem())
	}
	return false
}

// emptyOf is omitempty's test for a type, nil for a type it doesn't read.
func emptyOf(t reflect.Type) func(p unsafe.Pointer) bool {
	switch t.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		size := t.Size()
		return func(p unsafe.Pointer) bool {
			for _, b := range unsafe.Slice((*byte)(p), size) {
				if b != 0 {
					return false
				}
			}
			return true
		}
	case reflect.Float32:
		return func(p unsafe.Pointer) bool { return *(*float32)(p) == 0 }
	case reflect.Float64:
		return func(p unsafe.Pointer) bool { return *(*float64)(p) == 0 }
	case reflect.String:
		return func(p unsafe.Pointer) bool { return *(*string)(p) == "" }
	case reflect.Slice:
		return func(p unsafe.Pointer) bool { return (*sliceHdr)(p).len == 0 }
	case reflect.Pointer:
		return func(p unsafe.Pointer) bool { return *(*unsafe.Pointer)(p) == nil }
	case reflect.Map:
		return func(p unsafe.Pointer) bool { return reflect.NewAt(t, p).Elem().Len() == 0 }
	case reflect.Array:
		n := t.Len()
		return func(p unsafe.Pointer) bool { return n == 0 }
	}
	return nil
}

// fastPtr is the address of the field's value (a marker's inner value), or
// nil when it has none.
func (fi *fieldInfo) fastPtr(fv reflect.Value) unsafe.Pointer {
	v := fi.valueOf(fv)
	if !v.CanAddr() {
		return nil
	}
	return unsafe.Pointer(v.UnsafeAddr())
}

// codec is the field's value codec, nil when it takes the JSON path.
func (fi *fieldInfo) fastCodec(t reflect.Type) *codec {
	if k := fi.kind.spec(); k.emit != nil || k.hydrate != nil {
		return nil
	}
	return codecOf(t)
}

// fingerprint is the field's value as a hash.
func (fi *fieldInfo) fingerprint(fv reflect.Value) uint64 {
	if fi.codec != nil {
		if p := fi.fastPtr(fv); p != nil {
			return fi.codec.hash(p)
		}
	}
	b, _ := json.Marshal(fi.valueOf(fv).Interface())
	return maphash.Bytes(fpSeed, b)
}

// buildDec is the write side of a type's codec: JSON's canonical value into
// the memory of a value of t, as json.Unmarshal into a fresh one writes it
// (null leaves the zero value). Nil for a type the codec doesn't read.
func buildDec(t reflect.Type, seen map[reflect.Type]bool) func(p unsafe.Pointer, v any) error {
	if hasJSONForm(t) || seen[t] {
		return nil
	}
	bad := func(v any) error { return fmt.Errorf("cannot use %T as %s", v, t) }
	whole := func(v any, lo, hi float64) (float64, error) {
		f, ok := v.(float64)
		if !ok || f != math.Trunc(f) || f < lo || f > hi {
			return 0, bad(v)
		}
		return f, nil
	}
	switch t.Kind() {
	case reflect.Bool:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			b, ok := v.(bool)
			if !ok {
				return bad(v)
			}
			*(*bool)(p) = b
			return nil
		}
	case reflect.Int, reflect.Int64:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, err := whole(v, -1<<63, 1<<63-1)
			if err == nil {
				*(*int64)(p) = int64(f)
			}
			return err
		}
	case reflect.Int8:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, err := whole(v, math.MinInt8, math.MaxInt8)
			if err == nil {
				*(*int8)(p) = int8(f)
			}
			return err
		}
	case reflect.Int16:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, err := whole(v, math.MinInt16, math.MaxInt16)
			if err == nil {
				*(*int16)(p) = int16(f)
			}
			return err
		}
	case reflect.Int32:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, err := whole(v, math.MinInt32, math.MaxInt32)
			if err == nil {
				*(*int32)(p) = int32(f)
			}
			return err
		}
	case reflect.Uint, reflect.Uint64:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, err := whole(v, 0, 1<<53)
			if err == nil {
				*(*uint64)(p) = uint64(f)
			}
			return err
		}
	case reflect.Uint8:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, err := whole(v, 0, math.MaxUint8)
			if err == nil {
				*(*uint8)(p) = uint8(f)
			}
			return err
		}
	case reflect.Uint16:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, err := whole(v, 0, math.MaxUint16)
			if err == nil {
				*(*uint16)(p) = uint16(f)
			}
			return err
		}
	case reflect.Uint32:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, err := whole(v, 0, math.MaxUint32)
			if err == nil {
				*(*uint32)(p) = uint32(f)
			}
			return err
		}
	case reflect.Float64:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, ok := v.(float64)
			if !ok {
				return bad(v)
			}
			*(*float64)(p) = f
			return nil
		}
	case reflect.Float32:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			f, ok := v.(float64)
			if !ok || math.Abs(f) > math.MaxFloat32 {
				return bad(v)
			}
			*(*float32)(p) = float32(f)
			return nil
		}
	case reflect.String:
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			s, ok := v.(string)
			if !ok {
				return bad(v)
			}
			*(*string)(p) = s
			return nil
		}
	case reflect.Pointer:
		seen[t] = true
		defer delete(seen, t)
		e := buildDec(t.Elem(), seen)
		if e == nil {
			return nil
		}
		et := t.Elem()
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			n := reflect.New(et)
			if err := e(n.UnsafePointer(), v); err != nil {
				return err
			}
			*(*unsafe.Pointer)(p) = n.UnsafePointer()
			return nil
		}
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		seen[t] = true
		defer delete(seen, t)
		e := buildDec(t.Elem(), seen)
		if e == nil {
			return nil
		}
		es := t.Elem().Size()
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			l, ok := v.([]any)
			if !ok {
				return bad(v)
			}
			sl := reflect.MakeSlice(t, len(l), len(l))
			data := sl.UnsafePointer()
			for i, x := range l {
				if err := e(unsafe.Add(data, uintptr(i)*es), x); err != nil {
					return err
				}
			}
			reflect.NewAt(t, p).Elem().Set(sl)
			return nil
		}
	case reflect.Array:
		seen[t] = true
		defer delete(seen, t)
		e := buildDec(t.Elem(), seen)
		if e == nil {
			return nil
		}
		es, n := t.Elem().Size(), t.Len()
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			l, ok := v.([]any)
			if !ok {
				return bad(v)
			}
			for i := 0; i < n && i < len(l); i++ {
				if err := e(unsafe.Add(p, uintptr(i)*es), l[i]); err != nil {
					return err
				}
			}
			return nil
		}
	case reflect.Map:
		if t.Key().Kind() != reflect.String || hasJSONForm(t.Key()) {
			return nil
		}
		seen[t] = true
		defer delete(seen, t)
		e := buildDec(t.Elem(), seen)
		if e == nil {
			return nil
		}
		et, kt := t.Elem(), t.Key()
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			m, ok := v.(map[string]any)
			if !ok {
				return bad(v)
			}
			out := reflect.MakeMapWithSize(t, len(m))
			for k, x := range m {
				tmp := reflect.New(et)
				if err := e(tmp.UnsafePointer(), x); err != nil {
					return err
				}
				out.SetMapIndex(reflect.ValueOf(k).Convert(kt), tmp.Elem())
			}
			reflect.NewAt(t, p).Elem().Set(out)
			return nil
		}
	case reflect.Struct:
		seen[t] = true
		defer delete(seen, t)
		type fld struct {
			off uintptr
			dec func(unsafe.Pointer, any) error
		}
		fs := map[string]fld{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() || f.Anonymous {
				if f.Anonymous {
					return nil
				}
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, _, _ := strings.Cut(tag, ",")
			if name == "" {
				name = f.Name
			}
			d := buildDec(f.Type, seen)
			if d == nil {
				return nil
			}
			fs[name] = fld{f.Offset, d}
		}
		return func(p unsafe.Pointer, v any) error {
			if v == nil {
				return nil
			}
			m, ok := v.(map[string]any)
			if !ok {
				return bad(v)
			}
			for k, x := range m {
				f, ok := fs[k]
				if !ok {
					for name, g := range fs { // json matches names without regard to case
						if strings.EqualFold(name, k) {
							f, ok = g, true
							break
						}
					}
				}
				if ok {
					if err := f.dec(unsafe.Add(p, f.off), x); err != nil {
						return err
					}
				}
			}
			return nil
		}
	}
	return nil
}

// smallNums are the boxed floats 0..1023, which counters and ids mostly are:
// a state value of one costs no allocation.
var smallNums = func() (t [1024]any) {
	for i := range t {
		t[i] = float64(i)
	}
	return
}()

func numAny(f float64) any {
	if f >= 0 && f < 1024 {
		if i := int(f); float64(i) == f {
			return smallNums[i]
		}
	}
	return f
}
