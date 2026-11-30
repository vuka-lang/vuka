package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const configMain = `package main

import (
	"fmt"
	"os"

	"github.com/vuka-lang/web/v2"
	"github.com/vuka-lang/web/v2/config"
)

type payConfig struct {
	Retries  int
	Currency string
}

var pay = config.Section("pay", payConfig{Retries: 3, Currency: "EUR"})

func main() {
	if err := web.New().Build(); err != nil {
		fmt.Println("build:", err)
		os.Exit(1)
	}
	v, _ := config.Lookup("compile.implicit_ctx")
	fmt.Printf("implicit_ctx=%v from %s\n", v.Value, v.Layer)
	fmt.Printf("pay=%+v\n", pay.Get())
}
`

// TestEmbeddedConfigE2E: vuka build embeds the module's vuka.toml; the
// binary runs with it anywhere, a vuka.toml beside it overrides key by key
// (warning on a key only vuka build reads), an env var beats both, and
// --config-dump names each key's layer.
func TestEmbeddedConfigE2E(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	web := webCheckout(t)
	if !hasWebFunc(filepath.Join(web, "config"), "Embed") {
		needs(t, "github.com/vuka-lang/web/v2 at %s has no config.Embed; set VUKA_WEB", web)
	}
	root := localModule(t, web, map[string]string{
		"main.go":   configMain,
		"vuka.toml": "[compile]\nimplicit_ctx = true\n",
	})
	t.Setenv(twEnv, "off")
	t.Chdir(root)
	bin := t.TempDir()
	app := filepath.Join(bin, "app")
	var stderr bytes.Buffer
	if err := runGo("build", []string{"-o", app, "."}, io.Discard, &stderr); err != nil {
		t.Fatalf("vuka build: %v\n%s", err, stderr.Bytes())
	}
	if _, err := os.Stat(filepath.Join(root, configGoName)); err == nil {
		t.Errorf("vuka build wrote %s into the source tree", configGoName)
	}
	elsewhere := t.TempDir()
	run := func(env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command(app, args...)
		cmd.Dir = elsewhere
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", app, args, err, out)
		}
		return string(out)
	}
	out := run(nil)
	for _, want := range []string{"implicit_ctx=true from embedded", "pay={Retries:3 Currency:EUR}"} {
		if !strings.Contains(out, want) {
			t.Errorf("embedded config only: no %q in\n%s", want, out)
		}
	}

	os.WriteFile(filepath.Join(bin, "vuka.toml"), []byte("[compile]\nimplicit_ctx = false\n\n[pay]\nretries = 7\n"), 0o644)
	out = run([]string{"PAY_CURRENCY=USD"})
	for _, want := range []string{"implicit_ctx=false from beside binary", "pay={Retries:7 Currency:USD}", "vuka.toml:2 sets compile.implicit_ctx, which vuka build reads"} {
		if !strings.Contains(out, want) {
			t.Errorf("with a vuka.toml beside the binary: no %q in\n%s", want, out)
		}
	}

	out = run([]string{"PAY_CURRENCY=USD"}, "--config-dump")
	if strings.Contains(out, "pay={") {
		t.Errorf("--config-dump ran main:\n%s", out)
	}
	for _, want := range [][]string{
		{"pay.retries", "7", "beside binary"},
		{"pay.currency", `"USD"`, "env", "PAY_CURRENCY"},
		{"compile.implicit_ctx", "false", "beside binary", "no effect at run time"},
	} {
		if !hasLineWith(out, want) {
			t.Errorf("--config-dump: no line with %q in\n%s", want, out)
		}
	}

	os.WriteFile(filepath.Join(elsewhere, "ops.toml"), []byte("[pay]\nretrys = 1\n"), 0o644)
	cmd := exec.Command(app, "--config", "ops.toml")
	cmd.Dir = elsewhere
	if b, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(b), "ops.toml:2: unknown key retrys in [pay]: did you mean retries?") {
		t.Errorf("a typo in an override file: %v\n%s", err, b)
	}
}

func hasLineWith(out string, words []string) bool {
	for _, line := range strings.Split(out, "\n") {
		ok := true
		for _, w := range words {
			ok = ok && strings.Contains(line, w)
		}
		if ok {
			return true
		}
	}
	return false
}
