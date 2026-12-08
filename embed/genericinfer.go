package vuka

import "reflect"

// pathType is the Go type, as text, of a path of field names into the
// struct: what a tag of a generic component registered for several
// instantiations matches its attributes against. A marker field (State,
// Bind, URL) is the value it holds; "" for a path no struct field names.
func (s *pageSchema) pathType() func([]string) string {
	return func(path []string) string {
		t := s.typ
		for _, name := range path {
			for t.Kind() == reflect.Pointer {
				t = t.Elem()
			}
			if t.Kind() != reflect.Struct {
				return ""
			}
			f, ok := t.FieldByName(name)
			if !ok || !f.IsExported() {
				return ""
			}
			t = f.Type
			if t.Kind() == reflect.Struct && t.PkgPath() == reflect.TypeFor[Component]().PkgPath() {
				if v, ok := t.FieldByName("V"); ok {
					t = v.Type
				}
			}
		}
		return t.String()
	}
}
