package vuka

import (
	"context"
	"fmt"
	"io"
	"reflect"
)

// kindUpload is a vuka.Upload: files the engine receives and holds, never
// state a call carries. The manifest declares the field; an event is given
// the finished files.
var kindUpload = registerKind(&kindSpec{
	name:  "upload",
	match: func(f reflect.StructField, _ *depSet) bool { return f.Type == reflect.TypeFor[Upload]() },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		sp, err := uploadSpecOf(f.Tag.Get)
		if err != nil {
			return fmt.Errorf("vuka.Upload: %w", err)
		}
		fi.upload = sp
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		d := map[string]any{"kind": "upload"}
		if fi.upload.accept != "" {
			d["accept"] = fi.upload.accept
		}
		if fi.upload.maxSize > 0 {
			d["max_size"] = fi.upload.maxSize
		}
		if fi.upload.maxEntries > 0 {
			d["max_entries"] = fi.upload.maxEntries
		}
		return d
	},
})

func init() {
	onInstance(func(ctx context.Context, b *bridge, s *pageSchema, pv reflect.Value, cc *callState) {
		for _, fi := range s.fieldsOf(func(k *kindSpec) bool { return k.name == "upload" }) {
			up := settable(pv.Elem().FieldByIndex(fi.idx)).Addr().Interface().(uploadField)
			up.give(ctx, cc.uploads[fi.name], b.openUpload)
		}
	})
}

// openUpload reads a file the event in flight was given: the engine's
// file itself, in process.
func (b *bridge) openUpload(_ context.Context, ref string) (io.ReadCloser, error) {
	if b.engine == nil {
		return nil, ErrNoUpload
	}
	rc, err := b.engine.OpenUpload(ref)
	if err != nil {
		return nil, hostError(err)
	}
	return rc, nil
}
