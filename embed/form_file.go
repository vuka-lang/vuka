package vuka

import (
	"context"
	"io"
	"reflect"
)

// FormFile is a file a visitor sent to a form's field: the form carries a
// reference to it, never the bytes, as a full vuka form's ui.File does.
//
//	type Photo struct {
//		Caption string
//		Avatar  vuka.FormFile `accept:"image/*" max:"5MB" validate:"required"`
//	}
//
// The browser sends the file as soon as it is chosen, over HTTP with a
// progress bar, its size enforced while it streams; a submit that fails on
// another field keeps it. accept lists what the field takes as the HTML
// attribute does (image/*, .pdf), max its largest size (10MB when absent).
// The submit handler reads the file with Open, in the event only; Name, Size
// and Type describe it, Name being what the visitor's device called it:
// show it back, never use it as a path.
type FormFile struct {
	Name string
	Size int64
	Type string

	ref  string
	open func() (io.ReadCloser, error)
}

var fileType = reflect.TypeFor[FormFile]()

// Empty reports whether the field holds no file.
func (f FormFile) Empty() bool { return f.Name == "" && f.ref == "" }

// Open reads the file, while the submit's event runs.
func (f FormFile) Open() (io.ReadCloser, error) {
	if f.open == nil {
		return nil, ErrNoUpload
	}
	return f.open()
}

// bindFiles gives the files of a form value an event was handed their readers.
func (b *bridge) bindFiles(ctx context.Context, v reflect.Value) {
	spec := formSpecOf(v.Type())
	if spec == nil || !spec.files {
		return
	}
	for _, ff := range spec.fields {
		if ff.kind != "file" {
			continue
		}
		f := v.FieldByIndex(ff.idx).Addr().Interface().(*FormFile)
		if ref := f.ref; ref != "" {
			f.open = func() (io.ReadCloser, error) { return b.openUpload(ctx, ref) }
		}
	}
}
