package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/scanner"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/format"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// A fixer finds one kind of problem in a module and how to fix it.
type fixer struct {
	name, doc string
	find      func(m *fixModule) ([]fixChange, error)
}

type fixChange struct {
	what  string
	apply func() error
}

// fixModule is what fixers look at: the module, its Vuka packages, and their
// generated Go (when it transpiles).
type fixModule struct {
	root, modPath string
	pkgs          []*load.Package
	gens          []load.Generated
	genErr        error
	// notes are what a fixer left alone and why, printed after the changes.
	notes []string
	// named are the fixers named on the command line.
	named map[string]bool
}

var fixers = []fixer{
	{"orm-fields", "rename generated XFields values to XColumns, make relation hops methods, and rename the model annotation interface", fixORMFields},
	{"runtime", "require the Vuka runtime version this vuka generates code for", fixRuntime},
	{"static-names", "write statics as Type.Member in .vuka files, not by their Go names (User_Table)", fixStaticNames},
	{"orphans", "remove files vuka gen -inplace wrote for .vuka files that are gone", fixOrphans},
	{"attr-of", "rename vuka.Attr[T](c) to vuka.AttrOf[T](c) (v0.5.0: vuka.Attr is JSX's attribute type)", fixAttrOf},
	{"ui", "move UI code to github.com/vuka-lang/ui/v2 (v0.10.0): vuka.Node → ui.Node, vuka/live → ui/live, …, and import ui where JSX is used", fixUI},
	{"attributes", "write a live page's field tags (bind:, url:, defer:, validate:) and a model's orm: tags as attributes: @ui.Bind, @ui.URL, @ui.Defer, @validate.…, @orm.Elements{…}, @orm.Column(…), …; and a form field's single ui attributes as its tags: @ui.Label(\"x\") → label:\"x\", @ui.Min(3) → validate:\"min=3\", @ui.OneOf → @ui.Spec{Choices: …} (W0314)", fixAttributes},
	{"ui-structs", "write the ui kit's components as structs: ui.Card(ui.CardProps{…}) → ui.Card{…}, ui.Table(ui.TableProps[T]{…}) → ui.Table[T]{…}", fixUIStructs},
	{"shape-script", "write each .vuka.html file in the Go-header form in the <script lang=\"go\"> form (2.3): its Go in the script, the markup below", fixShapeScript},
	{"templates-package", "start each .vuka.html file with its package clause, the package of its directory", fixTemplatesPackage},
	{"hooks", "mark the methods earlier releases found a live page's hooks by (Mount, Changed, Load<Group>) with @ui.Mount, @ui.OnChange, @ui.Loads", fixHooks},
	{"db-schema", "rename orm.Schema values to orm.DBSchema (orm.Of[T](orm.Schema{…})): orm.Schema is a model's Schema method's", fixDBSchema},
	{"routes", "pass each pages/ tree's Routes() to web.New in the package main that owns it, importing it (W0701)", fixRoutes},
	{"ctx-vars", "read what the context processors give through their variables in vuka files: auth.Can(ctx, \"x\") → perms.Has(\"x\"), auth.Current(ctx) → user, web.Request(ctx).URL.Path → request.Path, … (W0402)", fixCtxVars},
	{"explicit-live", "embed ui.Live in each .vuka.html struct live by a hook or an event its markup sends (E0169)", fixExplicitLive},
	{"static-paths", "link the files app.Static serves with web.Asset in markup: src=\"/static/logo.png\" → src={web.Asset(\"/static/logo.png\")}, cached for good (W0404); run only when named", fixStaticPaths},
	{"graphql-params", "write a GraphQL argument's attribute before its parameter: @graphql.AsInt(\"lastID\") above a function → func F(@graphql.AsInt lastID int) (W0803)", fixGraphQLParams},
	{"graphql-args", "list the GraphQL arguments 2.14 makes required (a parameter of a value type is Int!), to make pointers of those a client may leave out; changes nothing; run only when named", fixGraphQLArgs},
	{"config-schema", "name vuka.toml's JSON schema on its first line (#:schema …), as vuka new writes it, for the editor's completion and checks", fixConfigSchema},
	{"embed-package", "write the embedding package (github.com/vuka-lang/vuka/embed/v2) as vuka: embed.Page → vuka.Component, embed.Url → vuka.URL, and the import without the alias that repeated the old name", fixEmbedPackage},
	{"embed-state", "write a live component of the first embed release as full vuka does: its own state is an unexported field (Count vuka.State[int] → count int) with the reads and writes in Go and in its markup, and vuka.State is browser state", fixEmbedState},
	{"embed-names", "write the paths of embed pages' markup by the Go names of the fields they read (t.label → t.Label), as the compile checks them", fixEmbedNames},
	{"queries", "write queries made for orm.Query as the Manager's: vuka.Or of fields → orm.Or, fn.Lower → orm.Lower, fn.In → InQuery, an Option First → orm.Optional(…First(ctx)), Objects.Manager() → Objects", fixQueries},
}

func fix(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("fix", flag.ContinueOnError)
	dry := fs.Bool("n", false, "only report what would change")
	attributes := fs.Bool("attributes", false, "the attributes fixer")
	hooks := fs.Bool("hooks", false, "the hooks fixer")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: vuka fix [-n] [--attributes] [--hooks] [fixer…]\n\nfixers:")
		for _, f := range fixers {
			fmt.Fprintf(fs.Output(), "  %-13s %s\n", f.name, f.doc)
		}
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	selected := map[string]bool{"attributes": *attributes, "hooks": *hooks}
	for k, on := range selected {
		if !on {
			delete(selected, k)
		}
	}
	for _, name := range fs.Args() {
		known := false
		for _, f := range fixers {
			known = known || f.name == name
		}
		if !known {
			fs.Usage()
			return fmt.Errorf("unknown fixer %q", name)
		}
		selected[name] = true
	}
	var said bytes.Buffer
	n, err := applyFixers(selected, *dry, io.MultiWriter(stdout, &said))
	if err == nil && n == 0 && said.Len() == 0 {
		fmt.Fprintln(stdout, "nothing to fix")
	}
	return err
}

// namedOnly are the fixers vuka fix runs only when named.
var namedOnly = map[string]bool{"static-paths": true, "graphql-args": true}

// applyFixers runs the selected fixers (all when none is) over the module
// in the current directory, reporting each change; it returns their number.
func applyFixers(selected map[string]bool, dry bool, stdout io.Writer) (int, error) {
	root, modPath, err := load.ModuleRoot(".")
	if err != nil {
		return 0, err
	}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r // Discover reports real paths
	}
	m := &fixModule{root: root, modPath: modPath, named: selected}
	if m.pkgs, err = load.Discover(root, modPath, root, true, nil); err != nil {
		return 0, err
	}
	tmp, err := mkTemp("vuka-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	m.gens, _, m.genErr = load.Transpile(routedPackages(root, modPath, m.pkgs), tmp, load.Options{Bare: true})

	n := 0
	for _, f := range fixers {
		if len(selected) > 0 && !selected[f.name] || len(selected) == 0 && namedOnly[f.name] {
			continue
		}
		changes, err := f.find(m)
		if err != nil {
			return n, fmt.Errorf("%s: %w", f.name, err)
		}
		for _, c := range changes {
			n++
			if dry {
				fmt.Fprintf(stdout, "%s (not applied): %s\n", f.name, c.what)
				continue
			}
			if err := c.apply(); err != nil {
				return n, fmt.Errorf("%s: %s: %w", f.name, c.what, err)
			}
			fmt.Fprintf(stdout, "%s: %s\n", f.name, c.what)
		}
		for _, note := range m.notes {
			fmt.Fprintf(stdout, "%s: %s\n", f.name, note)
		}
		m.notes = nil
	}
	return n, nil
}

// routedPackages are pkgs as vuka build and vet transpile them: with the
// folder routes' stubs, whose links bring a page package under a main's
// context processors. The fixers keep pkgs as found on disk, so the stubs
// go on copies. Routes that don't stub (a clash vet reports) leave pkgs.
func routedPackages(root, modPath string, pkgs []*load.Package) []*load.Package {
	cp := make([]*load.Package, len(pkgs))
	for i, p := range pkgs {
		q := *p
		q.Files = slices.Clip(p.Files)
		cp[i] = &q
	}
	out, err := scanRoutes(root, modPath, nil).stub(cp)
	if err != nil {
		return pkgs
	}
	return out
}

var requireRuntime = regexp.MustCompile(`(?m)^\s*(?:require\s+)?` + regexp.QuoteMeta(transpile.RuntimePath) + `\s+(v\S+)`)

// fixRuntime upgrades the runtime when the module's generated code needs a
// newer one than go.mod requires, or needs it and go.mod doesn't have it.
func fixRuntime(m *fixModule) ([]fixChange, error) {
	if m.modPath == transpile.RuntimePath {
		return nil, nil // the runtime's own module
	}
	needed := m.genErr != nil && strings.Contains(m.genErr.Error(), transpile.RuntimePath)
	for _, g := range m.gens {
		needed = needed || bytes.Contains(g.Src, []byte(strconv.Quote(transpile.RuntimePath)))
	}
	if !needed {
		return nil, nil
	}
	mod, err := os.ReadFile(filepath.Join(m.root, "go.mod"))
	if err != nil {
		return nil, err
	}
	have := ""
	if g := requireRuntime.FindSubmatch(mod); g != nil {
		have = string(g[1])
	}
	if have != "" && compareVersions(have, transpile.RuntimeVersion) >= 0 {
		return nil, nil
	}
	what := "require " + transpile.RuntimePath + " " + transpile.RuntimeVersion
	if have != "" {
		what = "upgrade " + transpile.RuntimePath + " " + have + " → " + transpile.RuntimeVersion
	}
	return []fixChange{{what, func() error {
		c := exec.Command("go", "get", transpile.RuntimePath+"@"+transpile.RuntimeVersion)
		c.Dir = m.root
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("%v\n%s", err, out)
		}
		return nil
	}}}, nil
}

// compareVersions orders vMAJOR.MINOR.PATCH versions; a pre-release or
// pseudo-version comes before its release.
func compareVersions(a, b string) int {
	parse := func(v string) (nums [3]int, pre bool) {
		v = strings.TrimPrefix(v, "v")
		if i := strings.IndexAny(v, "-+"); i >= 0 {
			v, pre = v[:i], true
		}
		for i, part := range strings.SplitN(v, ".", 3) {
			nums[i], _ = strconv.Atoi(part)
		}
		return nums, pre
	}
	an, ap := parse(a)
	bn, bp := parse(b)
	for i := range an {
		if an[i] != bn[i] {
			if an[i] < bn[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case ap && !bp:
		return -1
	case !ap && bp:
		return 1
	}
	return 0
}

var (
	staticVar  = regexp.MustCompile(`(?m)^(?:var|const) (_?[A-Za-z][A-Za-z0-9]*_[A-Za-z]\w*)\b`)
	staticFunc = regexp.MustCompile(`(?m)^func (_?[A-Za-z][A-Za-z0-9]*_[A-Za-z]\w*)\(`)
	staticHead = regexp.MustCompile(`(?m)^func\s+([A-Za-z]\w*)(?:\[[^\]]*\])?\.([A-Za-z]\w*)\s*\(`)
	structHead = regexp.MustCompile(`(?m)^type\s+([A-Za-z]\w*)(?:\[[^\]]*\])?\s+struct\s*\{`)
	staticLine = regexp.MustCompile(`(?m)^\s*static\s+([A-Za-z]\w*)`)
)

// structStatics are the type.member pairs of the static fields src's
// struct types declare.
func structStatics(src []byte) [][2]string {
	var out [][2]string
	for _, h := range structHead.FindAllSubmatchIndex(src, -1) {
		depth, end := 1, h[1]
		for ; end < len(src) && depth > 0; end++ {
			switch src[end] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		for _, x := range staticLine.FindAllSubmatch(src[h[1]:end], -1) {
			out = append(out, [2]string{string(src[h[2]:h[3]]), string(x[1])})
		}
	}
	return out
}

// fixStaticNames rewrites Go names of statics (User_Table, _User_count,
// User_New) in .vuka files to the way Vuka writes them (User.Table, …).
func fixStaticNames(m *fixModule) ([]fixChange, error) {
	vukaName := map[string]string{}
	add := func(goName string) {
		name := strings.TrimPrefix(goName, "_")
		typ, member, ok := strings.Cut(name, "_")
		if ok && !strings.HasPrefix(goName, "__") && typ != "" && member != "" {
			vukaName[goName] = typ + "." + member
		}
	}
	for _, g := range m.gens {
		for _, re := range []*regexp.Regexp{staticVar, staticFunc} {
			for _, x := range re.FindAllSubmatch(g.Src, -1) {
				add(string(x[1]))
			}
		}
	}
	for _, p := range m.pkgs {
		for _, f := range p.Files {
			if f.IsVuka() {
				var statics [][2]string
				for _, x := range staticHead.FindAllSubmatch(f.Src, -1) {
					statics = append(statics, [2]string{string(x[1]), string(x[2])})
				}
				for _, st := range append(statics, structStatics(f.Src)...) {
					if token.IsExported(st[1]) {
						add(st[0] + "_" + st[1])
					} else {
						add("_" + st[0] + "_" + st[1])
					}
				}
			}
		}
	}
	if len(vukaName) == 0 {
		return nil, nil
	}
	var changes []fixChange
	for _, p := range m.pkgs {
		for _, f := range p.Files {
			if !f.IsVuka() {
				continue
			}
			path := filepath.Join(p.Dir, f.Name)
			out, renames := renameIdents(f.Src, vukaName)
			if len(renames) == 0 {
				continue
			}
			rel, _ := filepath.Rel(m.root, path)
			out2 := out
			changes = append(changes, fixChange{
				what:  fmt.Sprintf("in %s, %s", rel, strings.Join(renames, ", ")),
				apply: func() error { return os.WriteFile(path, out2, 0o644) },
			})
		}
	}
	return changes, nil
}

// renameIdents replaces identifiers by name, outside strings and comments.
func renameIdents(src []byte, names map[string]string) ([]byte, []string) {
	fset := token.NewFileSet()
	file := fset.AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(file, src, func(token.Position, string) {}, 0)
	var b bytes.Buffer
	var renames []string
	last := 0
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.IDENT {
			continue
		}
		to, ok := names[lit]
		if !ok {
			continue
		}
		off := file.Offset(pos)
		b.Write(src[last:off])
		b.WriteString(to)
		last = off + len(lit)
		renames = append(renames, fmt.Sprintf("line %d %s → %s", file.Line(pos), lit, to))
	}
	b.Write(src[last:])
	return b.Bytes(), renames
}

var generatedFrom = regexp.MustCompile(`^// Code generated by vuka from (\S+\.vuka)\. DO NOT EDIT\.`)

var importRuntime = regexp.MustCompile(`(?m)^\s*(?:import\s+)?(\w+\s+)?"` + regexp.QuoteMeta(transpile.RuntimePath) + `"`)

// fixAttrOf renames the decorator helper vuka.Attr[T] to vuka.AttrOf[T] in the
// module's .vuka and .go files: a selector of the runtime package's name
// followed by an index, so JSX's vuka.Attr{…} literals stay.
func fixAttrOf(m *fixModule) ([]fixChange, error) {
	var changes []fixChange
	err := walkModule(m.root, func(path string) error {
		if !strings.HasSuffix(path, ".vuka") && !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name := ""
		if g := importRuntime.FindSubmatch(src); g != nil {
			name = "vuka"
			if alias := strings.TrimSpace(string(g[1])); alias != "" && alias != "_" && alias != "." {
				name = alias
			}
		} else if strings.HasSuffix(path, ".vuka") {
			name = "vuka" // .vuka files get the runtime without importing it
		}
		if name == "" || !bytes.Contains(src, []byte(name+".Attr")) {
			return nil
		}
		out, lines := renameAttr(src, name)
		if len(lines) == 0 {
			return nil
		}
		rel, _ := filepath.Rel(m.root, path)
		changes = append(changes, fixChange{
			what:  fmt.Sprintf("in %s, %s.Attr → %s.AttrOf on line %s", rel, name, name, strings.Join(lines, ", ")),
			apply: func() error { return os.WriteFile(path, out, 0o644) },
		})
		return nil
	})
	return changes, err
}

// renameAttr rewrites pkg.Attr[ to pkg.AttrOf[, outside strings and comments.
func renameAttr(src []byte, pkg string) ([]byte, []string) {
	fset := token.NewFileSet()
	file := fset.AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(file, src, func(token.Position, string) {}, 0)
	type tok struct {
		pos token.Pos
		tok token.Token
		lit string
	}
	var win [4]tok
	var b bytes.Buffer
	var lines []string
	last := 0
	for {
		pos, t, lit := s.Scan()
		if t == token.EOF {
			break
		}
		copy(win[:], win[1:])
		win[3] = tok{pos, t, lit}
		if win[0].tok == token.IDENT && win[0].lit == pkg && win[1].tok == token.PERIOD &&
			win[2].tok == token.IDENT && win[2].lit == "Attr" && win[3].tok == token.LBRACK {
			end := file.Offset(win[2].pos) + len("Attr")
			b.Write(src[last:end])
			b.WriteString("Of")
			last = end
			lines = append(lines, strconv.Itoa(file.Line(win[2].pos)))
		}
	}
	b.Write(src[last:])
	return b.Bytes(), lines
}

// walkModule calls visit for each file of the module, skipping hidden
// directories, node_modules, vendor, nested modules and vuka's build output.
func walkModule(root string, visit func(path string) error) error {
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "node_modules" ||
				name == "vendor" || fileExists(filepath.Join(path, "go.mod")) || fileExists(filepath.Join(path, load.Marker))) {
				return filepath.SkipDir
			}
			return nil
		}
		return visit(path)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// fixTemplatesPackage adds the package clause a template file without one
// is in: its directory's package.
func fixTemplatesPackage(m *fixModule) ([]fixChange, error) {
	var changes []fixChange
	err := walkModule(m.root, func(path string) error {
		if !strings.HasSuffix(path, ".vuka.html") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		pkg := templatePackage(path, src)
		out := format.TemplatePackage(src, pkg)
		if bytes.Equal(out, src) {
			return nil
		}
		rel, _ := filepath.Rel(m.root, path)
		changes = append(changes, fixChange{
			what:  fmt.Sprintf("%s: add package %s", rel, pkg),
			apply: func() error { return os.WriteFile(path, out, 0o644) },
		})
		return nil
	})
	return changes, err
}

// fixShapeScript writes the .vuka.html files in the Go-header form in the
// <script lang="go"> form, their Go and markup as written (vuka fmt
// -rewrite formats them too). A file in the script form already, or one it
// can't read as a shape (a broken one), stays.
func fixShapeScript(m *fixModule) ([]fixChange, error) {
	var changes []fixChange
	err := walkModule(m.root, func(path string) error {
		if !strings.HasSuffix(path, ".vuka.html") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out, ok := transpile.ToScriptForm(format.TemplatePackage(src, templatePackage(path, src)))
		if !ok {
			return nil
		}
		rel, _ := filepath.Rel(m.root, path)
		changes = append(changes, fixChange{
			what:  fmt.Sprintf("%s: the Go header into <script lang=\"go\">", rel),
			apply: func() error { return os.WriteFile(path, out, 0o644) },
		})
		return nil
	})
	return changes, err
}

// fixOrphans removes files vuka gen -inplace wrote whose .vuka is gone.
func fixOrphans(m *fixModule) ([]fixChange, error) {
	var changes []fixChange
	err := walkModule(m.root, func(path string) error {
		if !strings.HasSuffix(path, "_vuka.go") && !strings.HasSuffix(path, "_vuka_test.go") {
			return nil
		}
		head := make([]byte, 200)
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		n, _ := f.Read(head)
		f.Close()
		g := generatedFrom.FindSubmatch(head[:n])
		if g == nil || fileExists(filepath.Join(filepath.Dir(path), string(g[1]))) {
			return nil
		}
		rel, _ := filepath.Rel(m.root, path)
		changes = append(changes, fixChange{
			what:  fmt.Sprintf("remove %s (%s is gone)", rel, g[1]),
			apply: func() error { return os.Remove(path) },
		})
		return nil
	})
	return changes, err
}
