package vuka

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
	"unsafe"
)

type fcInner struct {
	A int8
	B float32
	C string `json:"c"`
}

type fcOuter struct {
	ID      int64
	Name    string `json:"name,omitempty"`
	Tags    []string
	Inner   fcInner
	Ptr     *fcInner
	Arr     [3]uint16
	M       map[string]int
	Skip    string `json:"-"`
	hidden  int
	F       float64
	Flag    bool `json:"flag,omitempty"`
	Nested  []fcInner
	NilList []int
}

func codecCheck[T any](t *testing.T, v T) {
	t.Helper()
	c := codecOf(reflect.TypeOf(v))
	if c == nil {
		t.Fatalf("%T has no codec", v)
	}
	p := unsafe.Pointer(&v)
	got, want := c.enc(p), jsonValue(v)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%T: fast form\n%#v\nJSON form\n%#v", v, got, want)
	}
}

func TestFastCodecMatchesJSON(t *testing.T) {
	codecCheck(t, 42)
	codecCheck(t, int8(-3))
	codecCheck(t, uint64(1<<53+1))
	codecCheck(t, float32(0.1))
	codecCheck(t, float64(2.5))
	codecCheck(t, "héllo\xffz")
	codecCheck(t, []int(nil))
	codecCheck(t, []int{})
	codecCheck(t, []int{1, 2})
	codecCheck(t, [2]bool{true, false})
	codecCheck(t, map[string][]int{"a": {1}, "b": nil})
	codecCheck(t, map[string]int(nil))
	n := 5
	codecCheck(t, &n)
	codecCheck(t, (*int)(nil))
	codecCheck(t, fcOuter{})
	codecCheck(t, fcOuter{
		ID: 7, Name: "x", Tags: []string{"a", "b"}, Inner: fcInner{1, 0.2, "z"}, Ptr: &fcInner{2, 1e30, ""},
		Arr: [3]uint16{1, 2, 3}, M: map[string]int{"k": 1}, Skip: "no", hidden: 3, F: -1.5, Flag: true,
		Nested: []fcInner{{1, 2, "a"}, {3, 4, "b"}}, NilList: []int{},
	})
}

func TestFastCodecRefusesWhatJSONOwns(t *testing.T) {
	type embedded struct{ fcInner }
	type withTime struct{ At time.Time }
	type withAny struct{ V any }
	type withStr struct {
		N int `json:",string"`
	}
	type withBytes struct{ B []byte }
	type withOmitZero struct {
		T int `json:",omitzero"`
	}
	for _, v := range []any{embedded{}, withTime{}, withAny{}, withStr{}, withBytes{}, withOmitZero{}, time.Time{}, map[int]int{}} {
		if codecOf(reflect.TypeOf(v)) != nil {
			t.Errorf("%T has a fast codec, and its JSON form is its own", v)
		}
	}
}

func fp[T any](v T) uint64 {
	return codecOf(reflect.TypeOf(v)).hash(unsafe.Pointer(&v))
}

func TestFastFingerprint(t *testing.T) {
	a := fcOuter{ID: 1, Tags: []string{"a"}, Nested: []fcInner{{1, 1, "a"}}}
	b := fcOuter{ID: 1, Tags: []string{"a"}, Nested: []fcInner{{1, 1, "a"}}}
	if fp(a) != fp(b) {
		t.Fatal("equal values, different fingerprints")
	}
	for name, mod := range map[string]func(*fcOuter){
		"id":         func(o *fcOuter) { o.ID = 2 },
		"tag":        func(o *fcOuter) { o.Tags[0] = "b" },
		"tags":       func(o *fcOuter) { o.Tags = append(o.Tags, "c") },
		"nested":     func(o *fcOuter) { o.Nested[0].A = 9 },
		"nilvsempty": func(o *fcOuter) { o.NilList = []int{} },
		"ptr":        func(o *fcOuter) { o.Ptr = &fcInner{} },
		"map":        func(o *fcOuter) { o.M = map[string]int{"x": 1} },
	} {
		c := fcOuter{ID: 1, Tags: []string{"a"}, Nested: []fcInner{{1, 1, "a"}}}
		mod(&c)
		if fp(c) == fp(a) {
			t.Errorf("%s: a changed value keeps its fingerprint", name)
		}
	}
	if fp(map[string]int{"a": 1, "b": 2}) != fp(map[string]int{"b": 2, "a": 1}) {
		t.Error("a map's fingerprint depends on its order")
	}
}

func TestFastDecodeIsTheEncodeBack(t *testing.T) {
	n := 5
	for _, v := range []any{
		fcOuter{},
		fcOuter{ID: 7, Name: "x", Tags: []string{"a", "b"}, Inner: fcInner{1, 0.5, "z"}, Ptr: &fcInner{2, 1e3, ""},
			Arr: [3]uint16{1, 2, 3}, M: map[string]int{"k": 1}, F: -1.5, Flag: true, Nested: []fcInner{{1, 2, "a"}}, NilList: []int{}},
		[]int{1, 2}, map[string][]int{"a": {1}}, &n, "s", uint8(200), int16(-3), 2.5, [2]bool{true, false},
	} {
		rt := reflect.TypeOf(v)
		c := codecOf(rt)
		if c == nil || c.dec == nil {
			t.Fatalf("%T has no decoder", v)
		}
		out := reflect.New(rt)
		src := reflect.New(rt)
		src.Elem().Set(reflect.ValueOf(v))
		raw := c.enc(src.UnsafePointer())
		if err := c.dec(out.UnsafePointer(), raw); err != nil {
			t.Fatalf("%T: %v", v, err)
		}
		// what json.Unmarshal of the same JSON gives
		want := reflect.New(rt)
		if err := json.Unmarshal(mustJSON(raw), want.Interface()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out.Elem().Interface(), want.Elem().Interface()) {
			t.Fatalf("%T: fast %#v, json %#v", v, out.Elem().Interface(), want.Elem().Interface())
		}
	}
	c := codecOf(reflect.TypeOf(int8(0)))
	var x int8
	for _, bad := range []any{"1", 1.5, 300.0, true} {
		if c.dec(unsafe.Pointer(&x), bad) == nil {
			t.Errorf("%v decodes into an int8", bad)
		}
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
