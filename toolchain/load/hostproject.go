package load

import (
	"os"
	"path/filepath"
)

// HostProject reports whether the vuka.toml at file is a host project's:
// an app of another language (a Python app's pages, served by the host
// engine) with no go.mod in its directory or any above it. Its file holds
// the tool tables vuka reads ([fmt] above all) beside the app's own tables
// and runtime settings ([server], [pay], a top-level dotenv), which the
// host engine resolves at run time; vuka's commands read their tables and
// leave the rest. A file inside a Go module is never one, so a Go project
// reads its file exactly as before.
func HostProject(file string) bool {
	abs, err := filepath.Abs(file)
	if err != nil {
		return false
	}
	for d := filepath.Dir(abs); ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return false
		}
		up := filepath.Dir(d)
		if up == d {
			return true
		}
		d = up
	}
}
