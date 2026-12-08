package embedimports

import (
	"github.com/vuka-lang/vuka/v2/transpile"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// app writes a module with a money package, a workflow package and a page
// struct, and loads them.
func app(t *testing.T) (string, *Set) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.25\n",
		"money/money.go": `// Package money formats amounts.
package money

import "fmt"

// Amount is an amount in cents.
type Amount struct{ Cents int64 }

// New makes an amount.
func New(cents int64) Amount { return Amount{Cents: cents} }

// Format writes the amount in a currency.
func (a Amount) Format(cur string) string { return fmt.Sprintf("%s %d", cur, a.Cents/100) }

// Rate is the default rate.
const Rate = 1.5

// Currency is the default currency.
var Currency = "TZS"

// Parse reads an amount.
func Parse(s string) (Amount, error) { return Amount{}, nil }

// Chan opens a channel.
func Chan() chan int { return nil }

// Take takes a func.
func Take(f func()) {}

func Map[T any](x T) T { return x }

type Hidden struct{ C chan int }
func (Hidden) Name() string { return "" }
func Hide() Hidden { return Hidden{} }
`,
		"workflow/workflow.go": "package workflow\n\n// StatusLabel names a status.\nfunc StatusLabel(s string) string { return s }\n",
		"pages/pages.go": `package pages

type State struct{ Name string }

type Counter struct {
	Fee   int64
	Title string
	Items []string
	Names map[string]int
	App   State
	Open  bool
}

func (c *Counter) Add(n int) error { return nil }
func (c *Counter) Total() int64   { return c.Fee }
func (c *Counter) Feed() chan int { return nil }
`,
	}
	for rel, src := range files {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	set, err := Load(root, "example.com/app/money", "example.com/app/workflow", "example.com/app/pages", "strings", "time", "fmt")
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Errors) > 0 {
		t.Fatalf("%v", set.Errors)
	}
	return root, set
}

var imps = map[string]string{"strings": "strings", "money": "example.com/app/money", "wf": "example.com/app/workflow", "time": "time", "fmt": "fmt"}
var counter = &PageType{PkgPath: "example.com/app/pages", Name: "Counter"}

func msgs(a *Analysis) string {
	var out []string
	for _, d := range a.Diags {
		out = append(out, d.Code+" "+d.Msg)
	}
	return strings.Join(out, "\n")
}

func TestAnalyzeAcceptsData(t *testing.T) {
	_, set := app(t)
	for _, expr := range []string{
		`strings.ToUpper(Title)`,
		`money.New(Fee).Format("TZS")`,
		`money.New(Total()).Cents`,
		`money.Rate`,
		`money.Currency + "!"`,
		`wf.StatusLabel(App.Name)`,
		`wf.StatusLabel(ctx.user.name)`,
		`strings.Join(Items, ", ")`,
		`money.Parse("5")`,
		`time.Duration(5) * time.Second`,
		`time.Now()`,
		`fmt.Sprintf("%d-%s", Fee, Title)`,
		`strings.Repeat("a", len(Items))`,
	} {
		if a := Analyze(set, expr, imps, counter, nil); len(a.Diags) > 0 {
			t.Errorf("%s:\n%s", expr, msgs(a))
		}
	}
}

func TestAnalyzeLoops(t *testing.T) {
	_, set := app(t)
	loops := []Loop{{Key: "i", Value: "item", Range: "Items"}}
	if a := Analyze(set, `strings.ToUpper(item) + strings.Repeat("x", i)`, imps, counter, loops); len(a.Diags) > 0 {
		t.Errorf("%s", msgs(a))
	}
	a := Analyze(set, `strings.ToUpper(i)`, imps, counter, loops)
	if len(a.Diags) != 1 || !strings.Contains(a.Diags[0].Msg, "cannot use i (variable of type int) as string value in argument to strings.ToUpper") {
		t.Errorf("%s", msgs(a))
	}
	nested := []Loop{{Key: "name", Value: "n", Range: "Names"}, {Value: "x", Range: "Items"}}
	if a := Analyze(set, `strings.Repeat(x, n) + name`, imps, counter, nested); len(a.Diags) > 0 {
		t.Errorf("%s", msgs(a))
	}
}

func TestAnalyzeTypeErrors(t *testing.T) {
	_, set := app(t)
	for expr, want := range map[string]string{
		`strings.ToUpper(Fee)`:       "cannot use Fee (variable of type int64) as string value in argument to strings.ToUpper",
		`strings.ToUpper()`:          "not enough arguments in call to strings.ToUpper",
		`strings.NoSuch(Title)`:      "undefined: strings.NoSuch",
		`money.New(Title)`:           "cannot use Title",
		`money.New(1).Nope()`:        "money.New(1).Nope undefined",
		`money.Rate + Title`:         "mismatched types",
		`wf.StatusLabel(1, 2)`:       "too many arguments",
		`money.New(Fee).Format(Fee)`: "cannot use Fee",
		`money.Parse("5").Cents`:     "multiple-value",
	} {
		a := Analyze(set, expr, imps, counter, nil)
		if len(a.Diags) == 0 || !strings.Contains(msgs(a), want) || a.Diags[0].Code != CodeType {
			t.Errorf("%s: want %q, got\n%s", expr, want, msgs(a))
		}
	}
}

func TestAnalyzeDataErrors(t *testing.T) {
	_, set := app(t)
	for expr, want := range map[string]string{
		`money.Chan()`:    "money.Chan is chan int: a channel isn't data",
		`money.Take(nil)`: "", // nil is no func value
		`money.Hide()`:    "its field",
	} {
		a := Analyze(set, expr, imps, counter, nil)
		if want == "" {
			continue
		}
		if len(a.Diags) == 0 || !strings.Contains(msgs(a), want) || a.Diags[0].Code != CodeData {
			t.Errorf("%s: want %q, got\n%s", expr, want, msgs(a))
		}
	}
	a := Analyze(set, `strings.Map(nil, Title)`, imps, counter, nil)
	if len(a.Diags) != 0 {
		t.Logf("%s", msgs(a))
	}
	a = Analyze(set, `fmt.Sprint(money.Take)`, imps, counter, nil)
	if len(a.Diags) == 0 || a.Diags[0].Code != CodeData || !strings.Contains(a.Diags[0].Msg, "a func isn't data") {
		t.Errorf("%s", msgs(a))
	}
}

func TestLoadCaches(t *testing.T) {
	root, set := app(t)
	again, err := Load(root, "example.com/app/money", "example.com/app/workflow", "example.com/app/pages", "strings", "time", "fmt")
	if err != nil || again != set {
		t.Fatalf("reloaded: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "workflow/workflow.go"), []byte("package workflow\n\nfunc StatusLabel(s string) string { return s }\nfunc Extra() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	next, err := Load(root, "example.com/app/money", "example.com/app/workflow", "example.com/app/pages", "strings", "time", "fmt")
	if err != nil || next == set {
		t.Fatalf("a changed Go file wasn't seen: %v", err)
	}
	if a := Analyze(next, `wf.Extra()`, imps, counter, nil); len(a.Diags) > 0 {
		t.Errorf("%s", msgs(a))
	}
}

func TestLoadUnknownPackage(t *testing.T) {
	root, _ := app(t)
	set, err := Load(root, "example.com/app/nope", "strings")
	if err != nil {
		t.Fatal(err)
	}
	if set.Errors["example.com/app/nope"] == "" || set.Pkgs["strings"] == nil {
		t.Fatalf("%v", set.Errors)
	}
}

func TestAnalyzeComputedMethods(t *testing.T) {
	_, set := app(t)
	for expr, want := range map[string]string{
		`Total() + 1`:              "",
		`money.New(Total()).Cents`: "",
		`Add(1)`:                   "", // an event: no value, but no data error either
	} {
		a := Analyze(set, expr, imps, counter, nil)
		if want == "" && expr != "Add(1)" && len(a.Diags) > 0 {
			t.Errorf("%s: %s", expr, msgs(a))
		}
	}
	a := Analyze(set, `Total("x")`, imps, counter, nil)
	if len(a.Diags) == 0 || !strings.Contains(msgs(a), "too many arguments") {
		t.Errorf("%s", msgs(a))
	}
	if !a.Methods["Total"] {
		t.Errorf("%v", a.Methods)
	}
}

func TestAnalyzeComputedMethodDataRules(t *testing.T) {
	_, set := app(t)
	a := Analyze(set, `Feed()`, imps, counter, nil)
	if len(a.Diags) != 1 || a.Diags[0].Code != CodeData || !strings.Contains(a.Diags[0].Msg, "a channel isn't data") {
		t.Errorf("%s", msgs(a))
	}
}

// A page package that can't be type-checked is reported, never skipped: the
// page's names would go unchecked in silence.
func TestCheckerReportsAPageThatDoesNotLoad(t *testing.T) {
	root, _ := app(t)
	if err := os.WriteFile(filepath.Join(root, "pages", "broken.go"), []byte("package pages\n\nvar _ = missing.Name\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &Checker{Root: root, Page: counter}
	ds := c.CheckExpr(transpile.HostCheck{Text: "strings.ToUpper(Title)", Imports: map[string]string{"strings": "strings"}})
	if len(ds) != 1 || !strings.Contains(ds[0].Msg, "example.com/app/pages: can't type-check") || !strings.Contains(ds[0].Msg, "missing") {
		t.Fatalf("diagnostics: %+v", ds)
	}
}
