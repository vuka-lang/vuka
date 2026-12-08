package embedimports

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func shareApp(t *testing.T, src string) (*Set, string) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.25\n",
		"shared/shared.go": `package shared

type Props map[string]any

type Nav struct {
	Users  bool ` + "`json:\"users\"`" + `
	Orders bool
	Hidden bool ` + "`json:\"-\"`" + `
	priv   bool
}

type Base struct{ ID int ` + "`json:\"id\"`" + ` }

type User struct {
	Base
	Name  string ` + "`json:\"name\"`" + `
	Nav   *Nav   ` + "`json:\"nav,omitempty\"`" + `
	Tags  []string
	Extra map[string]any
}

func nav() Nav { return Nav{} }
func user() *User { return &User{} }
func name() string { return "" }
func compute() map[string]any { return nil }

` + src,
	}
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	set, err := Load(root, "example.com/app/shared")
	if err != nil {
		t.Fatal(err)
	}
	return set, root
}

func TestAnalyzeShareLiteral(t *testing.T) {
	set, _ := shareApp(t, `
func Share() (Props, error) {
	return Props{
		"name": name(),
		"nav":  nav(),
		"user": user(),
		"menu": map[string]any{"a": 1, "b": nav()},
		"free": compute(),
	}, nil
}
`)
	sh := AnalyzeShare(set, ShareTarget{Pkg: "example.com/app/shared", Name: "Share"})
	if sh.Why != "" {
		t.Fatal(sh.Why)
	}
	want := map[string][]string{
		"":         {"free", "menu", "name", "nav", "user"},
		"menu":     {"a", "b"},
		"menu.b":   {"Orders", "users"},
		"nav":      {"Orders", "users"},
		"user":     {"Extra", "Tags", "id", "name", "nav"},
		"user.nav": {"Orders", "users"},
	}
	if !reflect.DeepEqual(sh.Members, want) {
		t.Fatalf("members\n got %v\nwant %v", sh.Members, want)
	}
}

func TestAnalyzeShareVariable(t *testing.T) {
	set, _ := shareApp(t, `
func Share(flag bool) (Props, error) {
	p := Props{"name": name()}
	if flag {
		p["nav"] = nav()
	}
	p["status"] = "ok"
	if name() == "" {
		return nil, nil
	}
	return p, nil
}
`)
	sh := AnalyzeShare(set, ShareTarget{Pkg: "example.com/app/shared", Name: "Share"})
	if sh.Why != "" {
		t.Fatal(sh.Why)
	}
	if got, want := sh.Members[""], []string{"name", "nav", "status"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys %v, want %v", got, want)
	}
	if got := sh.Members["nav"]; !reflect.DeepEqual(got, []string{"Orders", "users"}) {
		t.Fatalf("nav %v", got)
	}
}

func TestAnalyzeShareGivesUp(t *testing.T) {
	for name, tc := range map[string]struct{ src, why string }{
		"call": {`func Share() (Props, error) { return compute(), nil }`, "isn't a map literal"},
		"merged": {`func Share() (Props, error) {
	p := Props{"a": 1}
	merge(p)
	return p, nil
}
func merge(Props) {}`, "passed to"},
		"computed key": {`func Share() (Props, error) {
	k := name()
	return Props{k: 1}, nil
}`, "constant string"},
		"loop": {`func Share() (Props, error) {
	p := Props{}
	for _, k := range []string{"a"} { p[k] = 1 }
	return p, nil
}`, "constant string"},
	} {
		t.Run(name, func(t *testing.T) {
			set, _ := shareApp(t, tc.src)
			sh := AnalyzeShare(set, ShareTarget{Pkg: "example.com/app/shared", Name: "Share"})
			if sh.Members != nil || !strings.Contains(sh.Why, tc.why) {
				t.Fatalf("members %v, why %q; want a note with %q", sh.Members, sh.Why, tc.why)
			}
		})
	}
}
