package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// explain shows what Vuka makes of a file: each rewritten line beside the Go
// it became, then the code Vuka adds after the source, each labelled with the
// line it comes from. A .vuka.html file's Go is printed whole, after the
// calls of its markup given the render's ctx.
func explain(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	full := fs.Bool("full", false, "print the whole generated Go file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 1 && codeArg.MatchString(fs.Arg(0)) {
		return explainCode(fs.Arg(0), stdout)
	}
	if fs.NArg() == 2 && fs.Arg(0) == "client" {
		return explainClient(fs.Arg(1), stdout)
	}
	html := fs.NArg() == 1 && strings.HasSuffix(fs.Arg(0), ".vuka.html")
	if fs.NArg() != 1 || !strings.HasSuffix(fs.Arg(0), ".vuka") && !html {
		return errors.New("usage: vuka explain [-full] file.vuka | file.vuka.html | vuka explain E0201 | vuka explain client file.vuka.html")
	}
	path, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(path); err == nil {
		path = r
	}
	out, err := generate(path)
	if err != nil {
		return err
	}
	if html {
		writeImplicit(stdout, filepath.Base(path), out)
		writeDirectives(stdout, path, out.From)
		src := out.Src
		if b, err := format.Source(src); err == nil {
			src = b
		}
		_, err := stdout.Write(src)
		return err
	}
	if *full {
		_, err := stdout.Write(out.Src)
		return err
	}
	writeExplanation(stdout, filepath.Base(path), out)
	return nil
}

// generate transpiles the file's package and returns path's generated Go,
// bare: no header or line directives, so its lines are the source's lines.
// The package is transpiled with what it imports, through the module's Go
// packages too, exactly as the build does — the file's Go is taken from
// that run, never regenerated, so explain can't disagree with the build —
// and the errors it reports are the package's, or those of what it imports
// that stop it, never another package's.
func generate(path string) (load.Generated, error) {
	gens, err := transpileOwn(path, load.Options{Bare: true})
	if err != nil {
		return load.Generated{}, err
	}
	for _, g := range gens {
		if g.Source == path && g.Map != nil {
			return g, nil
		}
	}
	return load.Generated{}, fmt.Errorf("%s isn't in a package of this module", path)
}

// transpileOwn transpiles path's package with what it imports, as the
// build does (generate).
func transpileOwn(path string, opts load.Options) ([]load.Generated, error) {
	root, modPath, err := load.ModuleRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	pkgs, err := load.Discover(root, modPath, root, true, nil)
	if err != nil {
		return nil, err
	}
	var own []*load.Package
	for _, p := range pkgs {
		if realPathOf(p.Dir) == realPathOf(filepath.Dir(path)) && slices.ContainsFunc(p.Files, func(f transpile.File) bool { return f.Name == filepath.Base(path) }) {
			own = append(own, p)
		}
	}
	if len(own) > 0 {
		pkgs = load.Closure(pkgs, own)
	}
	tmp, err := mkTemp("vuka-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	gens, _, err := load.Transpile(pkgs, tmp, opts)
	return gens, err
}

// writeImplicit lists the calls of a .vuka.html file's markup given the
// render's ctx, which its markup doesn't write: where each is and the call
// it becomes. Its Go, printed after, has every call as it runs.
func writeImplicit(w io.Writer, name string, out load.Generated) {
	if len(out.Implicit) == 0 {
		fmt.Fprintf(w, "// %s: no call in its markup is given the render's ctx.\n\n", name)
		return
	}
	fmt.Fprintf(w, "// %s: the calls in its markup given the render's ctx (implicit ctx):\n", name)
	for _, c := range out.Implicit {
		if c.Off < 0 || c.Lparen < c.Off || c.Lparen >= len(out.From) {
			continue
		}
		line := bytes.Count(out.From[:c.Off], []byte("\n")) + 1
		col := c.Off - bytes.LastIndexByte(out.From[:c.Off], '\n')
		args := ""
		if c.Args {
			args = ", …"
		}
		fmt.Fprintf(w, "//\t%s:%d:%d\t%s(ctx%s)\n", name, line, col, strings.TrimSpace(string(out.From[c.Off:c.Lparen])), args)
	}
	fmt.Fprintln(w)
}

// writeDirectives lists the directives of the .vuka.html file at path,
// each as the block it lowers to: what its Go, printed after, was
// compiled from (docs/rfc/directives.md). A file with none adds nothing.
func writeDirectives(w io.Writer, path string, src []byte) {
	name := filepath.Base(path)
	var others []transpile.File
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		n := e.Name()
		if n != name && !strings.HasSuffix(n, "_test.go") && (strings.HasSuffix(n, ".go") || strings.HasSuffix(n, ".vuka") || strings.HasSuffix(n, ".vuka.html")) {
			if b, err := os.ReadFile(filepath.Join(filepath.Dir(path), n)); err == nil {
				others = append(others, transpile.File{Name: n, Src: b})
			}
		}
	}
	dirs := transpile.TemplateDirectives(name, src, others)
	if len(dirs) == 0 {
		return
	}
	fmt.Fprintf(w, "// %s: its directives, as the blocks they lower to:\n", name)
	for _, d := range dirs {
		if d.Off < 0 || d.End > len(src) {
			continue
		}
		start := bytes.LastIndexByte(src[:d.Off], '\n') + 1
		indent := string(src[start:d.Off])
		for i, l := range strings.Split(d.Block, "\n") {
			if i == 0 {
				fmt.Fprintf(w, "//\t%s:%d:%d\t%s\n", name, bytes.Count(src[:d.Off], []byte("\n"))+1, d.Off-start+1, l)
				continue
			}
			fmt.Fprintf(w, "//\t\t%s\n", strings.TrimPrefix(l, indent))
		}
	}
	fmt.Fprintln(w)
}

type explained struct {
	line   int // 1-based source line it's about
	after  bool
	source []string
	gen    []string
	note   string
}

func writeExplanation(w io.Writer, name string, out load.Generated) {
	src := out.From
	srcLines := strings.Split(string(src), "\n")
	genBody := strings.Split(string(out.Src[:out.Body]), "\n")
	lineOf := func(text []byte, off int) int { return bytes.Count(text[:min(off, len(text))], []byte("\n")) + 1 }

	// Lines of the source Vuka rewrote: the body keeps the source's lines.
	touched := map[int]bool{}
	var trailer []transpile.Piece
	for _, p := range out.Map.Pieces() {
		switch {
		case p.Gen >= out.Body:
			trailer = append(trailer, p)
		case !p.Copied && (p.SrcLen > 0 || p.GenLen > 0):
			for l := lineOf(src, p.Src); l <= lineOf(src, p.Src+max(p.SrcLen-1, 0)); l++ {
				touched[l] = true
			}
		}
	}
	var items []explained
	var lines []int
	for l := range touched {
		lines = append(lines, l)
	}
	sort.Ints(lines)
	for i := 0; i < len(lines); {
		j := i
		for j+1 < len(lines) && lines[j+1] == lines[j]+1 {
			j++
		}
		e := explained{line: lines[i]}
		moved := true
		for l := lines[i]; l <= lines[j]; l++ {
			e.source = append(e.source, at(srcLines, l))
			g := at(genBody, l)
			e.gen = append(e.gen, g)
			if t := strings.TrimSpace(g); t != "" && !strings.HasPrefix(t, "//") && !strings.HasPrefix(t, "/*") {
				moved = false
			}
		}
		if moved {
			e.gen, e.note = nil, "becomes a comment here; its Go is below"
		}
		items = append(items, e)
		i = j + 1
	}

	// Code Vuka adds after the source, in blocks separated by blank lines.
	tail := string(out.Src[out.Body:])
	pos := out.Body
	for _, block := range strings.Split(tail, "\n\n") {
		start := pos
		pos += len(block) + 2
		if strings.TrimSpace(block) == "" {
			continue
		}
		srcOff := -1
		for _, p := range trailer {
			if p.Gen < start+len(block) && p.Gen+p.GenLen > start && (srcOff < 0 || p.Src < srcOff) {
				srcOff = p.Src
			}
		}
		if srcOff < 0 {
			continue
		}
		l := lineOf(src, srcOff)
		items = append(items, explained{line: l, after: true, source: []string{at(srcLines, l)},
			gen: strings.Split(strings.Trim(block, "\n"), "\n")})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].line != items[j].line {
			return items[i].line < items[j].line
		}
		return !items[i].after && items[j].after
	})

	if len(items) == 0 {
		fmt.Fprintf(w, "%s is plain Go: Vuka leaves it as it is.\n", name)
		return
	}
	for _, e := range items {
		if e.after {
			fmt.Fprintf(w, "%s:%d  added after the code, for: %s\n", name, e.line, strings.TrimSpace(e.source[0]))
		} else {
			fmt.Fprintf(w, "%s:%d\n", name, e.line)
			for _, l := range e.source {
				fmt.Fprintf(w, "  vuka │ %s\n", l)
			}
		}
		if e.note != "" {
			fmt.Fprintf(w, "  go   │ (%s)\n", e.note)
		}
		for _, l := range e.gen {
			fmt.Fprintf(w, "  go   │ %s\n", l)
		}
		fmt.Fprintln(w)
	}
}

func at(lines []string, n int) string {
	if n-1 < len(lines) && n >= 1 {
		return strings.ReplaceAll(lines[n-1], "\t", "    ")
	}
	return ""
}
