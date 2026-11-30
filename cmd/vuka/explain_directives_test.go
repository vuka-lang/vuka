package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

const explainDirectivesPage = `<script lang="go">
package views

type Page struct {
	Admin bool
	Note  string
}
</script>

<section>
  <h1 vuka:if={Admin} class="title">Orders</h1>
  <p vuka:if={Note != ""}>
    {Note}
  </p>
</section>
`

// TestExplainDirectives: vuka explain shows each vuka:if of a template as
// the block it lowers to, then the Go the block compiled to.
func TestExplainDirectives(t *testing.T) {
	files := map[string]string{
		"main.go":              "package main\n\nimport _ \"example.com/app/views\"\n\nfunc main() {}\n",
		"views/page.vuka.html": explainDirectivesPage,
	}
	files["go.mod"], files["go.sum"] = testModule(t, "example.com/app")
	root := tempModule(t, files)
	t.Chdir(root)

	var out bytes.Buffer
	if err := explain([]string{filepath.Join(root, "views", "page.vuka.html")}, &out); err != nil {
		t.Fatalf("explain: %v", err)
	}
	want := "// page.vuka.html: its directives, as the blocks they lower to:\n" +
		"//\tpage.vuka.html:11:3\tif Admin { <h1 class=\"title\">Orders</h1> }\n" +
		"//\tpage.vuka.html:12:3\tif Note != \"\" { <p>\n" +
		"//\t\t  {Note}\n" +
		"//\t\t</p> }\n\n"
	got := out.String()
	if !strings.Contains(got, want) || !strings.Contains(got, "if pa.Admin {") || !strings.Contains(got, `if pa.Note != "" {`) {
		t.Errorf("vuka explain says:\n%s\nwant it to hold:\n%s", got, want)
	}
}
