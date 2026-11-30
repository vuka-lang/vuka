package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

const configUsage = `usage: vuka config schema [-o file]

Prints the JSON schema of vuka.toml: every table vuka reads, each key's
type, default and one-line doc, made from the same declarations the
commands decode the file by. -o writes it to file.

Editors with a TOML language server (Even Better TOML in VS Code, Zed,
JetBrains) read it from vuka.toml's first line, which vuka new writes:

	#:schema ` + load.ConfigSchemaURL + `

vuka vet checks vuka.toml against the same declarations.
`

// configCmd is vuka config: schema prints vuka.toml's JSON schema.
func configCmd(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "schema" {
		fmt.Fprint(stderr, configUsage)
		return exitStatus(2)
	}
	fs := flag.NewFlagSet("config schema", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(fs.Output(), configUsage) }
	out := fs.String("o", "", "write the schema to `file`")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return exitStatus(2)
	}
	if *out == "" {
		_, err := stdout.Write(load.ConfigSchema())
		return err
	}
	return os.WriteFile(*out, load.ConfigSchema(), 0o644)
}
