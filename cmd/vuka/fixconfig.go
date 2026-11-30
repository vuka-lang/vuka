package main

import (
	"bytes"
	"os"
	"path/filepath"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// fixConfigSchema puts the #:schema line naming vuka.toml's JSON schema at
// the top of the module's vuka.toml, as vuka new writes it, so a TOML
// language server completes and checks the file. A file without one is
// left alone, as is one naming a schema already.
func fixConfigSchema(m *fixModule) ([]fixChange, error) {
	file := filepath.Join(m.root, load.ConfigFile)
	src, err := os.ReadFile(file)
	if err != nil {
		return nil, nil
	}
	if bytes.HasPrefix(bytes.TrimLeft(src, " \t\r\n"), []byte("#:schema")) {
		return nil, nil
	}
	return []fixChange{{"vuka.toml: name its JSON schema (#:schema " + load.ConfigSchemaURL + ")", func() error {
		return os.WriteFile(file, withSchemaLine(src), 0o644)
	}}}, nil
}

// withSchemaLine is vuka.toml's text with the #:schema line first.
func withSchemaLine(src []byte) []byte {
	line := "#:schema " + load.ConfigSchemaURL + "\n"
	if len(bytes.TrimSpace(src)) == 0 {
		return []byte(line)
	}
	return append([]byte(line+"\n"), src...)
}
