package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"

	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// textFlags is -text, given once for each template.
type textFlags struct {
	list []string
	set  bool
}

func (t *textFlags) String() string { return "" }

func (t *textFlags) Set(s string) error {
	t.list, t.set = append(t.list, s), true
	return nil
}

// textIR prints the texts the templates compile to, a list in their order:
// what a host SDK puts in a component's title and crumbs
// (transpile.EmitTextIR).
func textIR(tmpls []string, compact bool, stdout io.Writer) error {
	out := make([]hostir.PageText, len(tmpls))
	for i, s := range tmpls {
		t, err := transpile.EmitTextIR(s)
		if err != nil {
			return err
		}
		out[i] = t
	}
	b, err := hostir.MarshalTexts(out, irIndent(compact))
	if err != nil {
		return err
	}
	_, err = stdout.Write(b)
	return err
}

// headIR prints the document a head file compiles to, {"head", "lang"}
// (transpile.EmitHeadIR).
func headIR(fs *flag.FlagSet, compact bool, stdout io.Writer, usage error) error {
	if fs.NArg() != 1 {
		return usage
	}
	src, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	doc, err := transpile.EmitHeadIR(filepath.Clean(fs.Arg(0)), src)
	if err != nil {
		return err
	}
	b, err := hostir.MarshalDocument(doc, irIndent(compact))
	if err != nil {
		return err
	}
	_, err = stdout.Write(b)
	return err
}

func irIndent(compact bool) string {
	if compact {
		return ""
	}
	return "  "
}
