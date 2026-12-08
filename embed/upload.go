package vuka

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/vuka-lang/ui/v2/live/host"
)

// Upload is the files a visitor sends to a field of the page: the
// browser sends each as soon as it is chosen, over HTTP with a progress
// bar, so the form and the page carry nothing of it, and an event reads
// the finished files. The tags say what the field takes:
//
//	Avatar vuka.Upload `accept:"image/*" max:"5MB" entries:"1"`
//
// and the markup places its control, which shows each file going up:
//
//	<input type="file" upload={Avatar}/>
//
// accept is the HTML attribute's list (image/*, .pdf, application/pdf)
// matched against the file's name, its declared type and the type its
// first bytes show; max is the largest size ("5MB", "500KB", bytes; 10MB
// when absent); entries is how many files the field holds at once (one
// when absent: a new file replaces the one held). A refused file is never
// stored and the page never hears of it: the control shows why.
//
// In an event, Entries lists the files that finished and Open reads one.
// A file is consumed once: when an event that opened it succeeds, it is
// removed and leaves the field; an event that fails keeps every file.
// Files the page never consumed go with the page. Markup reads the
// field's state as members: {Avatar.busy}, {Avatar.error}, and for each
// of Avatar.entries its name, size, type, progress and done.
type Upload struct {
	files []UploadFile
	read  func(ctx context.Context, ref string) (io.ReadCloser, error)
	ctx   context.Context
}

// UploadFile is a finished file of an upload field.
type UploadFile struct {
	// Ref names the file for Open, valid while the event that lists it runs.
	Ref string
	// Name is what the visitor's device called it: show it back, never use
	// it as a path.
	Name string
	// Size is its size in bytes.
	Size int64
	// Type is the type its first bytes show, else the browser's.
	Type string

	up *Upload
}

// Entries are the files the field holds that finished uploading, as the
// event that runs was given them.
func (u *Upload) Entries() []UploadFile { return u.files }

// First is the field's first finished file, for a field that takes one.
func (u *Upload) First() (UploadFile, bool) {
	if len(u.files) == 0 {
		return UploadFile{}, false
	}
	return u.files[0], true
}

// ErrNoUpload is what Open answers for a file the event wasn't given:
// consumed, of another page, or read after its event ended.
var ErrNoUpload = errors.New("vuka: no such upload: it is consumed, another page's, or its event ended")

// Open reads the file with ref. The reader is valid while the event runs;
// reading it makes the file consumed once the event succeeds.
func (u *Upload) Open(ref string) (io.ReadCloser, error) {
	for _, f := range u.files {
		if f.Ref == ref {
			return f.Open()
		}
	}
	return nil, ErrNoUpload
}

// Open reads the file.
func (f UploadFile) Open() (io.ReadCloser, error) {
	if f.up == nil || f.up.read == nil {
		return nil, ErrNoUpload
	}
	return f.up.read(f.up.ctx, f.Ref)
}

// uploadField is how the bridge reaches an Upload without its type.
type uploadField interface {
	give(ctx context.Context, files []host.UploadEntry, read func(ctx context.Context, ref string) (io.ReadCloser, error))
}

func (u *Upload) give(ctx context.Context, files []host.UploadEntry, read func(ctx context.Context, ref string) (io.ReadCloser, error)) {
	u.ctx, u.read = ctx, read
	u.files = u.files[:0]
	for _, e := range files {
		u.files = append(u.files, UploadFile{Ref: e.Ref, Name: e.Name, Size: e.Size, Type: e.Type, up: u})
	}
}

// uploadSpec is an Upload field's tags.
type uploadSpec struct {
	accept     string
	maxSize    int64
	maxEntries int
}

func uploadSpecOf(tag func(string) string) (*uploadSpec, error) {
	sp := &uploadSpec{accept: tag("accept")}
	if m := tag("max"); m != "" {
		n, err := parseSize(m)
		if err != nil {
			return nil, fmt.Errorf("max:%q: %w", m, err)
		}
		sp.maxSize = n
	}
	if e := tag("entries"); e != "" {
		n, err := strconv.Atoi(e)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("entries:%q: how many files the field holds, one or more", e)
		}
		sp.maxEntries = n
	}
	return sp, nil
}

// parseSize reads "5MB", "500KB", "2GB" or a plain byte count.
func parseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	mult := int64(1)
	for _, u := range []struct {
		suffix string
		n      int64
	}{{"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30}, {"K", 1 << 10}, {"M", 1 << 20}, {"G", 1 << 30}, {"B", 1}} {
		if strings.HasSuffix(s, u.suffix) {
			s, mult = strings.TrimSpace(strings.TrimSuffix(s, u.suffix)), u.n
			break
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("a size is bytes, or a number with KB, MB or GB")
	}
	return int64(n * float64(mult)), nil
}
