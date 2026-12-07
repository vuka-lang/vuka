// Package embedimports is what the toolchain knows of the Go packages an
// embed page's markup calls (transpile.ParseHostScript): it loads them with
// go/types, type-checks the calls of an expression, and writes the registry
// of the packages' exported functions, constants and variables the app
// registers for the engine to run.
//
// A package is loaded from the compiler's export data (go list -export), so
// the standard library, the module's own packages and its dependencies all
// load the same way, as fast as the build cache, and are cached until a Go
// file of the module or its go.mod changes.
package embedimports
