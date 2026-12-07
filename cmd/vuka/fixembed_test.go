package main

import (
	"strings"
	"testing"
)

func TestRewriteEmbedImport(t *testing.T) {
	const imp = `"github.com/vuka-lang/vuka/embed/v2"`
	cases := []struct {
		name, src, want string
		notes           string
	}{
		{
			name: "unaliased default",
			src:  "package p\n\nimport " + imp + "\n\ntype C struct {\n\tembed.Page\n\tStep embed.Url[int]\n}\n\nvar _ = embed.Provide\n",
			want: "package p\n\nimport " + imp + "\n\ntype C struct {\n\tvuka.Component\n\tStep vuka.URL[int]\n}\n\nvar _ = vuka.Provide\n",
		},
		{
			name: "explicit embed alias loses it",
			src:  "package p\n\nimport embed " + imp + "\n\ntype C struct{ embed.Page }\n",
			want: "package p\n\nimport " + imp + "\n\ntype C struct{ vuka.Component }\n",
		},
		{
			name: "stdlib embed beside it",
			src:  "package p\n\nimport (\n\t\"embed\"\n\tvembed " + imp + "\n)\n\n//go:embed x\nvar fs embed.FS\n\ntype C struct{ vembed.Page }\n",
			want: "package p\n\nimport (\n\t\"embed\"\n\tvembed " + imp + "\n)\n\n//go:embed x\nvar fs embed.FS\n\ntype C struct{ vembed.Component }\n",
		},
		{
			name:  "vuka taken keeps an alias",
			src:   "package p\n\nimport " + imp + "\n\nfunc f() { vuka := 1; _ = vuka; _ = embed.Provide }\n",
			want:  "package p\n\nimport embed " + imp + "\n\nfunc f() { vuka := 1; _ = vuka; _ = embed.Provide }\n",
			notes: "the name vuka is taken",
		},
		{
			name: "already migrated",
			src:  "package p\n\nimport " + imp + "\n\ntype C struct{ vuka.Component }\n",
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, n, notes := rewriteEmbedImport("p.go", []byte(c.src), false)
			if c.want == "" {
				if n != 0 {
					t.Fatalf("changed a migrated file: %s", out)
				}
				return
			}
			if string(out) != c.want {
				t.Fatalf("got:\n%s\nwant:\n%s", out, c.want)
			}
			if c.notes != "" && !strings.Contains(strings.Join(notes, "\n"), c.notes) {
				t.Fatalf("notes %v, want %q", notes, c.notes)
			}
		})
	}
}

func TestRewriteEmbedImportPageByName(t *testing.T) {
	src := "package p\n\nimport \"github.com/vuka-lang/vuka/embed/v2\"\n\ntype C struct{ embed.Page }\n\nfunc (c *C) F() { c.Page.Flash(\"info\", \"x\") }\n"
	files := map[string][]byte{"p.go": []byte(src)}
	by := pageFieldNamed([]string{"p.go"}, files)
	if !by {
		t.Fatal("c.Page is a field reached by name")
	}
	out, _, notes := rewriteEmbedImport("p.go", []byte(src), by)
	if !strings.Contains(string(out), "struct{ vuka.Page }") || strings.Contains(string(out), "Component") {
		t.Fatalf("the field keeps its name:\n%s", out)
	}
	if len(notes) == 0 {
		t.Fatal("no note for the field left as Page")
	}
}

func TestFixEmbedPackage(t *testing.T) {
	dir := module(t, map[string]string{
		"pages/c.go": "package pages\n\nimport embed \"github.com/vuka-lang/vuka/embed/v2\"\n\ntype C struct {\n\tembed.Page\n\tN embed.Url[int]\n}\n",
		"main.go":    "package main\n\nfunc main() {}\n",
	})
	chdir(t, dir)
	var out strings.Builder
	if err := fix([]string{"embed-package"}, &out); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, dir+"/pages/c.go")
	if !strings.Contains(got, "vuka.Component") || !strings.Contains(got, "vuka.URL[int]") || strings.Contains(got, "embed ") {
		t.Fatalf("not fixed:\n%s", got)
	}
	out.Reset()
	if err := fix([]string{"embed-package"}, &out); err != nil || !strings.Contains(out.String(), "nothing to fix") {
		t.Fatalf("a second run changes nothing: %v %s", err, out.String())
	}
}
