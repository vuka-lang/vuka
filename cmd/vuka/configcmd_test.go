package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// TestUIDeclsDecoded: vuka ui's decoders read every key load.ConfigDecls
// declares for [ui] and [ui.libraries.<name>], and refuse one it doesn't,
// so the schema documents what vuka ui reads.
func TestUIDeclsDecoded(t *testing.T) {
	value := func(k load.ConfigKey) string {
		if k.Kind == load.KindStrings {
			return `["a"]`
		}
		return `"a"`
	}
	ui, _ := load.ConfigDecl("ui")
	for _, k := range ui.Keys {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "vuka.toml"), []byte(fmt.Sprintf("[ui]\ncomponents = \"c\"\npackage = \"design\"\n%s = %s\n", k.Name, value(k))), 0o644)
		if _, _, err := readUIConfig(dir); err != nil && !strings.Contains(err.Error(), "twice") {
			t.Errorf("[ui] %s: %v", k.Name, err)
		}
	}
	lib, _ := load.ConfigDecl("ui.libraries.widgets")
	for _, k := range lib.Keys {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "vuka.toml"), []byte(fmt.Sprintf("[ui.libraries.widgets]\n%s = %s\n", k.Name, value(k))), 0o644)
		if _, err := readUILib(dir); err != nil {
			t.Errorf("[ui.libraries.<name>] %s: %v", k.Name, err)
		}
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "vuka.toml"), []byte("[ui]\ncomponents = \"c\"\npackage = \"design\"\nstlye = \"default\"\n"), 0o644)
	if _, _, err := readUIConfig(dir); err == nil || !strings.Contains(err.Error(), "unknown key stlye in [ui] (did you mean style?)") {
		t.Errorf("stlye: %v", err)
	}
}

func TestConfigSchemaCmd(t *testing.T) {
	var out, errw bytes.Buffer
	if err := configCmd([]string{"schema"}, &out, &errw); err != nil || !bytes.Equal(out.Bytes(), load.ConfigSchema()) {
		t.Fatalf("%v %s", err, errw.String())
	}
	file := filepath.Join(t.TempDir(), "schema.json")
	if err := configCmd([]string{"schema", "-o", file}, &out, &errw); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); !bytes.Equal(b, load.ConfigSchema()) {
		t.Errorf("-o wrote %s", b)
	}
	if err := configCmd(nil, &out, &errw); err != exitStatus(2) || !strings.Contains(errw.String(), "vuka config schema") {
		t.Errorf("no subcommand: %v %s", err, errw.String())
	}
}

func TestFixConfigSchema(t *testing.T) {
	root := t.TempDir()
	m := &fixModule{root: root}
	if cs, _ := fixConfigSchema(m); cs != nil {
		t.Fatalf("no vuka.toml: %v", cs)
	}
	file := filepath.Join(root, "vuka.toml")
	os.WriteFile(file, []byte("[fmt]\nwidth = 90\n"), 0o644)
	cs, _ := fixConfigSchema(m)
	if len(cs) != 1 {
		t.Fatalf("%v", cs)
	}
	if err := cs[0].apply(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "#:schema "+load.ConfigSchemaURL+"\n\n[fmt]\nwidth = 90\n" {
		t.Errorf("%s", b)
	}
	if cs, _ := fixConfigSchema(m); cs != nil {
		t.Errorf("twice: %v", cs)
	}
}
