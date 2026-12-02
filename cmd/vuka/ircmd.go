package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// irCmd prints the template IR a host build compiles a template to.
func irCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("ir", flag.ContinueOnError)
	compact := fs.Bool("compact", false, "print the IR on one line")
	layout := fs.Bool("layout", false, "compile a layout: {children} is where the page it wraps renders")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || !strings.HasSuffix(fs.Arg(0), ".vuka.html") {
		return errors.New("usage: vuka ir [-compact] [-layout] file.vuka.html")
	}
	src, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	emit := transpile.EmitIR
	if *layout {
		emit = transpile.EmitLayoutIR
	}
	tree, err := emit(filepath.Clean(fs.Arg(0)), src)
	if err != nil {
		return err
	}
	indent := "  "
	if *compact {
		indent = ""
	}
	b, err := hostir.Marshal(tree, indent)
	if err != nil {
		return err
	}
	_, err = stdout.Write(b)
	return err
}
