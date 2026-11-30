package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// explainClient lists everything that keeps a .vuka.html component from
// @ui.Client: its package is compiled with the file's struct taken as
// @ui.Client (transpile.Options.AssumeClient), and each refusal the client
// tier makes — every read, construct and helper body at once, E0372 to
// E0375 — is printed at its place with what to do.
func explainClient(arg string, w io.Writer) error {
	if !strings.HasSuffix(arg, ".vuka.html") {
		return errors.New("usage: vuka explain client file.vuka.html")
	}
	path, err := filepath.Abs(arg)
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(path); err == nil {
		path = r
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	name := filepath.Base(path)
	typ := "the component"
	if m := regexp.MustCompile(`(?m)^type[ \t]+(\w+)[ \t]+struct\b`).FindSubmatch(src); m != nil {
		typ = string(m[1])
	}
	has := regexp.MustCompile(`(?m)^[ \t]*@\w+\.Client\b`).Match(src)
	_, err = transpileOwn(path, load.Options{Bare: true, AssumeClient: path})
	var list transpile.ErrorList
	if err != nil && !errors.As(err, &list) {
		return err
	}
	var refused, other transpile.ErrorList
	for _, e := range list {
		if transpile.IsClientRefusal(string(e.Code)) {
			refused = append(refused, e)
		} else {
			other = append(other, e)
		}
	}
	if len(refused) == 0 && len(other) > 0 {
		return err
	}
	cwd, _ := os.Getwd()
	cwd = realPathOf(cwd)
	rel := func(p string) string {
		if r, err := filepath.Rel(cwd, p); err == nil && !strings.HasPrefix(r, "..") {
			return r
		}
		return p
	}
	switch {
	case len(refused) == 0 && has:
		fmt.Fprintf(w, "%s: %s is a client component, and nothing in it is refused.\n", name, typ)
		return nil
	case len(refused) == 0:
		fmt.Fprintf(w, "%s: %s qualifies for @ui.Client: write it above type %s.\n", name, typ, typ)
		return nil
	case has:
		fmt.Fprintf(w, "%s: %s, a client component, has %s to change:\n\n", name, typ, counted(len(refused), "thing"))
	default:
		fmt.Fprintf(w, "%s: for @ui.Client, %s has %s to change:\n\n", name, typ, counted(len(refused), "thing"))
	}
	for _, e := range refused {
		msg := strings.TrimPrefix(e.Msg, "a client component reads only its props, states and helpers; ")
		fmt.Fprintf(w, "  %s:%d:%d  %s  %s\n", rel(e.Pos.Filename), e.Pos.Line, e.Pos.Column, e.Code, msg)
		if help := e.Help; help != "" {
			if !has {
				help = strings.TrimSuffix(help, ", or drop @ui.Client")
			}
			fmt.Fprintf(w, "      → %s\n", help)
		}
	}
	if len(other) > 0 {
		fmt.Fprintf(w, "\nand %s the build reports besides:\n", counted(len(other), "other error"))
		for _, e := range other {
			fmt.Fprintf(w, "  %s:%d:%d  %s\n", rel(e.Pos.Filename), e.Pos.Line, e.Pos.Column, e.Text())
		}
	}
	fmt.Fprintf(w, "\nThe ladder: server event → JS command → behavior → client component → island (vuka explain E0372).\n")
	return nil
}

// counted is n of w: 1 thing, 3 things.
func counted(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}
