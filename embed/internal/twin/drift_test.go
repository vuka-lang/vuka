package twin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// The Go beside each page is what the compiler makes of it now.
func TestTwinsAreTheCompilersOutput(t *testing.T) {
	names, err := filepath.Glob("*.vuka.html")
	if err != nil || len(names) == 0 {
		t.Fatalf("no pages: %v", err)
	}
	var files []transpile.File
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, transpile.File{Name: n, Src: b})
	}
	r, err := transpile.Package(files, transpile.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Files {
		name := transpile.GoName(f.Name)
		if got, _ := os.ReadFile(name); string(got) != string(f.Src) {
			t.Errorf("%s isn't the compiler's Go for %s: write it again (see doc.go)", name, f.Name)
		}
	}
}
