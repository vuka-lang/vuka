package vukalaravel

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
)

const boardOnDisk = `<main><p class="item">%s {Item}</p><p class="who">{Who}</p><button class="probe" onClick={Probe()}>go</button></main>`

// With Pages set, the checked-out tree serves in debug while it exists and
// a save is served in process; the embedded tree serves when it is absent,
// and always in production.
func TestPagesDirBesidePagesInDebug(t *testing.T) {
	get := func(c *laraveltest.Client) string { return c.Get("/board").AssertOK().Body }

	base := t.TempDir()
	file := filepath.Join(base, "resources", "pages", "board.vuka.html")
	writeFile(t, file, fmt.Sprintf(boardOnDisk, "disk1"))
	client := appAt(t, base, Config[TUser]{Pages: boardFS}, true)
	if body := get(client); !strings.Contains(body, "disk1") {
		t.Fatalf("the tree on disk isn't served in debug:\n%s", body)
	}
	writeFile(t, file, fmt.Sprintf(boardOnDisk, "disk2"))
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(get(client), "disk2") {
		if time.Now().After(deadline) {
			t.Fatal("a saved page isn't served")
		}
		time.Sleep(100 * time.Millisecond)
	}

	embedded := appAt(t, t.TempDir(), Config[TUser]{Pages: boardFS}, true)
	if body := get(embedded); !strings.Contains(body, `class="item">`) || strings.Contains(body, "disk") {
		t.Fatalf("with no directory the embedded tree serves:\n%s", body)
	}

	prod := t.TempDir()
	writeFile(t, filepath.Join(prod, "resources", "pages", "board.vuka.html"), fmt.Sprintf(boardOnDisk, "disk1"))
	if body := get(appAt(t, prod, Config[TUser]{Pages: boardFS}, false)); strings.Contains(body, "disk") {
		t.Fatalf("production served the directory:\n%s", body)
	}
}
