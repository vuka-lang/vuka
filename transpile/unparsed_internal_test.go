package transpile

import (
	"strings"
	"testing"
)

// unparsed names the source place the first parse error of the generated
// Go maps to, and the generated line, so a rewriting bug is an error at the
// author's file:line instead of a silent failure in go build.
func TestUnparsed(t *testing.T) {
	ok := []byte("package p\n\nfunc f() int { return 1 }\n")
	if _, _, bad := unparsed(ok, nil); bad {
		t.Fatal("valid Go reported")
	}
	// the source's "return <p/>" was copied as is: its offsets map one to one
	src := "package p\n\nfunc f() any { return <p/> }\n"
	m := &SourceMap{segs: []segment{{gen: 0, src: 0, genLen: len(src), srcLen: len(src), copy: true}}}
	off, msg, bad := unparsed([]byte(src), m)
	if !bad {
		t.Fatal("invalid Go not reported")
	}
	if want := strings.Index(src, "<p/>"); off != want {
		t.Errorf("offset %d, want %d (the <)", off, want)
	}
	if !strings.Contains(msg, `in the generated "func f() any { return <p/> }"`) {
		t.Errorf("message %q doesn't quote the generated line", msg)
	}
	// text vuka wrote has no exact place: the nearest mapped one before it
	m = &SourceMap{segs: []segment{{gen: 0, src: 0, genLen: 10, srcLen: 10, copy: true}}}
	if off, _, _ := unparsed([]byte(src), m); off != 10 {
		t.Errorf("unmapped error at %d, want 10, the end of the last mapped text", off)
	}
}
