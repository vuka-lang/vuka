package load

import (
	"bytes"
	"encoding/json"
	"strings"
)

// ConfigSchema is the JSON schema of vuka.toml made from ConfigDecls: each
// table, and each key's type, default and doc. Editors with a TOML
// language server (Taplo, Even Better TOML, Zed, JetBrains) read it through
// the file's first line, #:schema ConfigSchemaURL, for completion, hover
// docs and validation. docs/public/vuka.toml.schema.json is this, checked
// for drift by the docs tests; vuka config schema prints it.
func ConfigSchema() []byte {
	root := object("vuka.toml: a project's settings for the vuka command, next to its go.mod. Every table and key is optional.")
	root["$schema"] = "http://json-schema.org/draft-07/schema#"
	root["$id"] = ConfigSchemaURL
	root["title"] = "vuka.toml"
	for _, t := range ConfigDecls {
		name, family := strings.CutSuffix(t.Name, ".*")
		parts := strings.Split(name, ".")
		parent := root
		for _, p := range parts[:len(parts)-1] {
			props := parent["properties"].(map[string]any)
			if props[p] == nil {
				props[p] = object("")
			}
			parent = props[p].(map[string]any)
		}
		last, props := parts[len(parts)-1], parent["properties"].(map[string]any)
		table := tableSchema(t)
		if family {
			// A table of named tables. [ui] icons is a key of [ui] too, so
			// ui.icons is either.
			fam := map[string]any{"type": "object", "description": t.Doc, "additionalProperties": table}
			if prev, ok := props[last].(map[string]any); ok {
				fam = map[string]any{"description": prev["description"], "anyOf": []any{prev, fam}}
			}
			props[last] = fam
			continue
		}
		props[last] = table
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func object(doc string) map[string]any {
	o := map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
	if doc != "" {
		o["description"] = doc
	}
	return o
}

func tableSchema(t ConfigTable) map[string]any {
	o := object(t.Doc)
	props := o["properties"].(map[string]any)
	var required []string
	for _, k := range t.Keys {
		props[k.Name] = keySchema(k)
		if k.Required {
			required = append(required, k.Name)
		}
	}
	if len(required) > 0 {
		o["required"] = required
	}
	if t.Rest != nil {
		o["additionalProperties"] = keySchema(*t.Rest)
	}
	return o
}

func keySchema(k ConfigKey) map[string]any {
	s := map[string]any{"type": string(k.Kind), "description": k.Doc}
	if k.Default != nil {
		s["default"] = k.Default
	}
	switch k.Kind {
	case KindStrings:
		item := map[string]any{"type": "string"}
		if len(k.Enum) > 0 {
			item["enum"] = k.Enum
		}
		s["items"] = item
		if len(k.Enum) > 0 {
			s["uniqueItems"] = true
		}
	case KindString:
		if len(k.Enum) > 0 {
			s["enum"] = k.Enum
		}
	case KindInt:
		if k.Min != 0 {
			s["minimum"] = k.Min
		}
	}
	return s
}
