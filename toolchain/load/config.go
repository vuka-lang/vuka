package load

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ConfigFile is a project's settings, next to its go.mod: the [fmt] table
// vuka fmt lays files out by (toolchain/format), the [compile] and [vet]
// tables the compiler reads, the [db] table the link generator reads, and
// the [ui] tables vuka ui reads. ConfigDecls declares every key.
const ConfigFile = "vuka.toml"

// Compile are a module's compiler settings, vuka.toml's [compile] and
// [vet] tables:
//
//	[compile]
//	implicit_ctx = false  # a call in markup gets no implicit ctx (default true)
//
//	[vet]
//	wrap_errors = true    # warn on a bare ? on a call into another package (default false)
type Compile struct {
	// NoImplicitCtx is implicit_ctx = false: a call in markup one
	// context.Context short is E0162 (transpile.Options.NoImplicitCtx).
	NoImplicitCtx bool
	// WrapErrors is [vet] wrap_errors = true: a bare ? on a call into
	// another package is W0111 (transpile.Options.WrapErrors).
	WrapErrors bool
}

// LoadCompile reads the compiler settings of the module holding dir: the
// [compile] table of the vuka.toml next to its go.mod, or the first one
// found walking up from dir to it. No file is the defaults.
func LoadCompile(dir string) (Compile, error) {
	p, b, err := FindConfig(dir)
	if err != nil || b == nil {
		return Compile{}, err
	}
	return ParseCompile(p, b)
}

// FindConfig is the vuka.toml of the module holding dir, and its text: nil
// when there is none.
func FindConfig(dir string) (string, []byte, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, err
	}
	for d := abs; ; {
		p := filepath.Join(d, ConfigFile)
		if b, err := os.ReadFile(p); err == nil {
			return p, b, nil
		}
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return "", nil, nil
		}
		up := filepath.Dir(d)
		if up == d {
			return "", nil, nil
		}
		d = up
	}
}

// compileSettings are the modules' compiler settings a run has read, by
// the directory of a package of each.
type compileSettings map[string]Compile

func (m compileSettings) of(dir string) (Compile, error) {
	if c, ok := m[dir]; ok {
		return c, nil
	}
	c, err := LoadCompile(dir)
	if err != nil {
		return c, err
	}
	m[dir] = c
	return c, nil
}

// ParseCompile reads vuka.toml's [compile] and [vet] tables; file names
// it in errors.
func ParseCompile(file string, src []byte) (Compile, error) {
	var c Compile
	err := ParseConfig(file, src, "compile", func(key, value string, at func(string, ...any) error) error {
		switch key {
		case "implicit_ctx":
			b, err := strconv.ParseBool(value)
			if err != nil || value != "true" && value != "false" {
				return at("implicit_ctx is true or false")
			}
			c.NoImplicitCtx = !b
		}
		return nil
	})
	if err != nil {
		return c, err
	}
	err = ParseConfig(file, src, "vet", func(key, value string, at func(string, ...any) error) error {
		switch key {
		case "wrap_errors":
			b, err := strconv.ParseBool(value)
			if err != nil || value != "true" && value != "false" {
				return at("wrap_errors is true or false")
			}
			c.WrapErrors = b
		}
		return nil
	})
	return c, err
}

// ParseConfig reads vuka.toml — tables of key = value lines and # comments
// — calling set for each key of table; file names it in errors, which at
// makes with the key's line. A table ConfigDecls doesn't declare, a key
// table's declaration hasn't, or a key outside a table, is an error, so set
// sees declared keys alone. In a host project's file (HostProject) the
// tables ConfigDecls doesn't declare, and keys outside a table, are the
// app's own, read by the host engine at run time, and are skipped.
func ParseConfig(file string, src []byte, table string, set func(key, value string, at func(string, ...any) error) error) error {
	return parseConfig(file, src, table, func(key, value string, _ int, at func(string, ...any) error) error {
		return set(key, value, at)
	})
}

// parseConfig is ParseConfig, set given the key's line too.
func parseConfig(file string, src []byte, table string, set func(key, value string, line int, at func(string, ...any) error) error) error {
	in := ""
	hosted := HostProject(file)
	for n, line := range strings.Split(string(src), "\n") {
		l := strings.TrimSpace(stripTOMLComment(line))
		if l == "" {
			continue
		}
		at := func(format string, args ...any) error {
			return fmt.Errorf("%s:%d: %s", file, n+1, fmt.Sprintf(format, args...))
		}
		if strings.HasPrefix(l, "[") {
			if !strings.HasSuffix(l, "]") {
				return at("a table's name ends with ]")
			}
			in = strings.TrimSpace(l[1 : len(l)-1])
			if _, ok := ConfigDecl(in); !ok && !hosted {
				return at("%s", unknownTable(in))
			}
			continue
		}
		if _, ok := ConfigDecl(in); hosted && (in == "" || !ok) {
			continue // the app's: its lines may be TOML this reader doesn't parse
		}
		key, value, ok := strings.Cut(l, "=")
		if !ok {
			return at("expected key = value")
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if in == "" {
			return at("%s is outside a table: write it under [%s]", key, table)
		}
		if in != table {
			continue
		}
		if decl, _ := ConfigDecl(in); decl != nil {
			if _, ok := decl.Key(key); !ok {
				return at("%s", decl.unknownKey(in, key))
			}
		}
		if err := set(key, value, n+1, at); err != nil {
			return err
		}
	}
	return nil
}

func stripTOMLComment(l string) string {
	in := false
	for i := 0; i < len(l); i++ {
		switch l[i] {
		case '"':
			in = !in
		case '#':
			if !in {
				return l[:i]
			}
		}
	}
	return l
}
