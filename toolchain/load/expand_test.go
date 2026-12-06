package load

import (
	"path/filepath"
	"sync"
	"testing"
)

// expandModule writes a module depending on a second module whose API uses
// generic methods that mention their own type parameters in instantiations:
// db.Query's Paginate[T] returns *pager.Paginator[T], and Paginator[T]'s
// Map[U] returns *Paginator[U]. Expanding that export data used to recurse
// forever (#714): each lazy method substitution mints a fresh type parameter
// and with it a fresh Paginator instance, so a visited set keyed by type
// identity never sees the same type twice.
func expandModule(t *testing.T) string {
	t.Helper()
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOWORK", "off")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dep := filepath.Join(base, "framework")
	write(t, filepath.Join(dep, "go.mod"), "module example.com/framework\n\ngo 1.27\n")
	write(t, filepath.Join(dep, "pager", "pager.go"), `package pager

type Paginator[T any] struct{ items []T }

func (p *Paginator[T]) Items() []T { return p.items }

func (p *Paginator[T]) Map[U any](fn func(T) U) *Paginator[U] {
	return &Paginator[U]{}
}
`)
	write(t, filepath.Join(dep, "db", "db.go"), `package db

import "example.com/framework/pager"

type Query struct{ table string }

func (q *Query) Where(col string) *Query { return q }

func (q *Query) Paginate[T any](page int) (*pager.Paginator[T], error) {
	return &pager.Paginator[T]{}, nil
}
`)
	root := filepath.Join(base, "shop")
	write(t, filepath.Join(root, "go.mod"), "module shop\n\ngo 1.27\n\nrequire example.com/framework v0.0.0\n\nreplace example.com/framework => ../framework\n")
	write(t, filepath.Join(root, "app", "app.go"), `package app

import "example.com/framework/db"

func Q() *db.Query {
	q := &db.Query{}
	return q.Where("name")
}
`)
	return root
}

// TestExpandGenericMethodCycle is the #714 regression: expanding the export
// data of a dependency whose generic methods instantiate their own type with
// their own type parameters must terminate (it used to overflow the stack).
func TestExpandGenericMethodCycle(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	root := expandModule(t)
	im := NewImporter(root, "")
	locked := &lockedImporter{mu: &sync.Mutex{}, imp: im}
	for _, path := range []string{"example.com/framework/db", "shop/app"} {
		pkg, err := locked.Import(path)
		if err != nil {
			t.Fatal(err)
		}
		if pkg == nil || !pkg.Complete() {
			t.Fatalf("package %s not loaded", path)
		}
	}
}
