package load

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// embedMods are the embed packages' module paths: a module requiring one
// serves pages from Go, compiling their markup at run time.
var embedMods = [][]byte{
	[]byte("github.com/vuka-lang/vuka/embed/v2"),
	[]byte("github.com/vuka-lang/vuka/embed/laravel/v2"),
}

type embedAnswer struct {
	mod  time.Time
	size int64
	uses bool
}

var embedAnswers sync.Map // module root → embedAnswer

// UsesEmbed reports whether the module at root is an embed app: its go.mod
// requires the embed package or embed/laravel. A directory of runtime
// markup in one is a pages tree the embed engine compiles, which is what
// lets a template's script be imports alone.
func UsesEmbed(root string) bool {
	gomod := filepath.Join(root, "go.mod")
	info, err := os.Stat(gomod)
	if err != nil {
		return false
	}
	if v, ok := embedAnswers.Load(root); ok {
		if a := v.(embedAnswer); a.mod.Equal(info.ModTime()) && a.size == info.Size() {
			return a.uses
		}
	}
	b, err := os.ReadFile(gomod)
	if err != nil {
		return false
	}
	uses := false
	for _, m := range embedMods {
		uses = uses || bytes.Contains(b, m)
	}
	embedAnswers.Store(root, embedAnswer{info.ModTime(), info.Size(), uses})
	return uses
}
