package docs

import (
	"bytes"
	"os"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// schemaFile is vuka.toml's JSON schema as the site serves it, at
// load.ConfigSchemaURL.
const schemaFile = "public/vuka.toml.schema.json"

// TestConfigSchema: the committed schema is the one the declarations make,
// so a key added to vuka.toml ships documented.
func TestConfigSchema(t *testing.T) {
	want := load.ConfigSchema()
	if *update {
		if err := os.WriteFile(schemaFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(schemaFile)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date (%v): go test ./docs -run TestConfigSchema -update", schemaFile, err)
	}
}
