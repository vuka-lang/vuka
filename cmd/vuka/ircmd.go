package main

import (
	"errors"
	"flag"
	"fmt"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// irCmd prints the template IR a host build compiles a template to: a
// page's tree, with its component tags checked against the build's
// components; a component's declaration, for a template under the
// components directory; or, given no file, every component's.
func irCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("ir", flag.ContinueOnError)
	compact := fs.Bool("compact", false, "print the IR on one line")
	compDir := fs.String("components", "", "the build's components `dir` (default: the nearest components directory up from the file)")
	layout := fs.Bool("layout", false, "compile a layout: {children} is where the page it wraps renders")
	sigList := fs.String("signals", "", "the page's signals, comma-separated: `fields` the host keeps in the browser")
	if err := fs.Parse(args); err != nil {
		return err
	}
	usage := errors.New("usage: vuka ir [-compact] [-components dir] [-layout] [-signals a,b] [file.vuka.html]")
	if fs.NArg() > 1 || fs.NArg() == 1 && !strings.HasSuffix(fs.Arg(0), ".vuka.html") {
		return usage
	}
	signals, err := signalNames(*sigList)
	if err != nil {
		return err
	}
	if len(signals) > 0 && (*layout || fs.NArg() == 0) {
		return errors.New("vuka ir: -signals names a page's signals: a layout or a component has none")
	}
	if *layout {
		return layoutIR(fs, *compact, stdout, usage)
	}
	indent := "  "
	if *compact {
		indent = ""
	}
	file := ""
	if fs.NArg() == 1 {
		file = filepath.Clean(fs.Arg(0))
	}
	dir := *compDir
	if dir == "" {
		start := "."
		if file != "" {
			start = filepath.Dir(file)
		}
		dir = findComponents(start)
	}
	if file == "" && dir == "" {
		return usage
	}
	comps, err := readTemplates(dir)
	if err != nil {
		return err
	}
	var pages []transpile.HostTemplate
	inComps := false
	if file != "" {
		for _, c := range comps {
			if sameFile(c.Name, file) {
				inComps = true
			}
		}
		if !inComps {
			src, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			pages = append(pages, transpile.HostTemplate{Name: file, Src: src, Signals: signals})
		}
	}
	if inComps && len(signals) > 0 {
		return errors.New("vuka ir: -signals names a page's signals: a layout or a component has none")
	}
	b, err := transpile.EmitHost(pages, comps)
	if err != nil {
		return err
	}
	var out []byte
	switch {
	case file == "":
		out, err = hostir.MarshalComponents(b.Components, indent)
	case inComps:
		name := transpile.HostComponentName(file)
		for _, c := range b.Components {
			if c.Name == name {
				out, err = hostir.MarshalComponent(c, indent)
			}
		}
	default:
		out, err = hostir.Marshal(b.Pages[file], indent)
	}
	if err != nil {
		return err
	}
	_, err = stdout.Write(out)
	return err
}

// layoutIR prints a layout's tree: the one file, compiled by
// transpile.EmitLayoutIR.
func layoutIR(fs *flag.FlagSet, compact bool, stdout io.Writer, usage error) error {
	if fs.NArg() != 1 {
		return usage
	}
	src, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	tree, err := transpile.EmitLayoutIR(filepath.Clean(fs.Arg(0)), src)
	if err != nil {
		return err
	}
	indent := "  "
	if compact {
		indent = ""
	}
	out, err := hostir.Marshal(tree, indent)
	if err != nil {
		return err
	}
	_, err = stdout.Write(out)
	return err
}

// findComponents is the components directory nearest dir: dir itself when
// it is one, else one in dir or a directory above it; "" when there is
// none.
func findComponents(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	if filepath.Base(abs) == "components" {
		return dir
	}
	for d := dir; ; d = filepath.Join(d, "..") {
		c := filepath.Join(d, "components")
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
		a, err := filepath.Abs(d)
		if err != nil || filepath.Dir(a) == a {
			return ""
		}
	}
}

// readTemplates is every .vuka.html under dir; none when dir is "".
func readTemplates(dir string) ([]transpile.HostTemplate, error) {
	if dir == "" {
		return nil, nil
	}
	var out []transpile.HostTemplate
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != dir && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".vuka.html") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out = append(out, transpile.HostTemplate{Name: filepath.Clean(path), Src: src})
		return nil
	})
	return out, err
}

// signalNames is -signals' names: comma-separated identifiers, each once.
func signalNames(list string) ([]string, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	var out []string
	seen := map[string]bool{}
	for _, n := range strings.Split(list, ",") {
		n = strings.TrimSpace(n)
		if !token.IsIdentifier(n) {
			return nil, fmt.Errorf("vuka ir: -signals: %q isn't a field's name", n)
		}
		if seen[n] {
			return nil, fmt.Errorf("vuka ir: -signals: %s twice", n)
		}
		seen[n] = true
		out = append(out, n)
	}
	return out, nil
}
