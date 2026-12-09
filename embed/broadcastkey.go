package vuka

import (
	"fmt"
	"go/token"
	"reflect"
	"strings"
)

// A page or live component shares one render of a broadcast among its
// sessions as full vuka's ui.Live{Key: …} does, by a key on its embed:
//
//	type Feed struct {
//		vuka.Component `key:"Room"`
//		Room  string
//		items []string
//	}
//
// `key:""` shares among every session on the same URL; `key:"Room"` among
// those whose Room (an exported string or integer field) is the same. A
// group's sessions take one Info call and render once. As in full vuka the
// key adds to what the engine groups by (the component, its place, the URL),
// and an instance whose render is personal (a form, uploads, ctx.user) keeps
// its own render.

// keySpec is the embed's key tag: Const for `key:""`, else the field.
type keySpec struct {
	field string
}

// keyOf reads the embed field's key tag; nil without one.
func keyOf(s *pageSchema, f reflect.StructField) (*keySpec, error) {
	v, ok := f.Tag.Lookup("key")
	if !ok {
		return nil, nil
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return &keySpec{}, nil
	}
	if !token.IsIdentifier(v) {
		return nil, fmt.Errorf("embed: %s's key %q: a key is \"\" or the name of one of its exported string or integer fields; a key computed from several (Room + \":\" + Lang) isn't available yet", s.name, v)
	}
	return &keySpec{field: v}, nil
}

// checkKey checks the key's field once the fields are known.
func (s *pageSchema) checkKey() error {
	k := s.key
	if k == nil {
		return nil
	}
	if s.shared {
		return fmt.Errorf("embed: %s is shared: it renders once for every page already, so its embed takes no key", s.name)
	}
	if k.field == "" {
		return nil
	}
	sf, ok := s.typ.FieldByName(k.field)
	if !ok || !sf.IsExported() || len(sf.Index) != 1 {
		return fmt.Errorf("embed: %s's key names %s, which is none of its exported fields", s.name, k.field)
	}
	switch sf.Type.Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
	default:
		if !strings.HasPrefix(sf.Type.Name(), "URL[") {
			return fmt.Errorf("embed: %s's key names %s, a %s: a key is a string or an integer", s.name, k.field, sf.Type)
		}
	}
	return nil
}

// manifestKey is the manifest's "key" of s; nil when it shares no render.
func manifestKey(s *pageSchema) map[string]any {
	switch {
	case s.key == nil:
		return nil
	case s.key.field == "":
		return map[string]any{"const": ""}
	}
	return map[string]any{"path": []string{s.key.field}}
}
