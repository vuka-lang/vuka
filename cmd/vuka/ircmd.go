package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// irCmd prints the template IR a host build compiles a template to: a
// page's tree, with its component tags checked against the build's
// components; a component's declaration, for a template under the
// components directory; or, given no file, every component's.
func irCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("ir", flag.ContinueOnError)
	compact := fs.Bool("compact", false, "print the IR on one line")
	compDir := fs.String("components", "", "the build's components `dir` (default: the nearest components directory up from the file)")
	layout := fs.Bool("layout", false, "compile a layout: {children} is where the page it wraps renders (a root layout's <body>)")
	head := fs.Bool("head", false, "compile the document's head: layouts/head.vuka.html, or a root layout's <head> and <html lang>")
	var texts textFlags
	fs.Var(&texts, "text", "compile a title's or a breadcrumb's `template`, \"Room {room}\" (repeatable; prints a list)")
	islandsDir := fs.String("islands", "", "the build's islands `dir`, whose component files its tags place (default: the nearest islands directory up from the file)")
	ctxFlag := fs.String("context", "", "the app's template variables, as the manifest's \"context\" (JSON, or @file): reads of them, and of the built-ins, are checked")
	stateFlag := fs.String("state", "", "the page's state fields, comma-separated (\"\" for none): with -context, a name that is neither is an error")
	sigList := fs.String("signals", "", "the page's signals, comma-separated: `fields` the host keeps in the browser")
	importList := fs.String("imports", "", "the modules the page's markup may call, comma-separated `name=path` (a bare path is named by its last element): a host whose code isn't Go declares them here")
	liveList := fs.String("live", "", "the build's live components, as JSON `[{\"name\", \"params\":[{\"name\", \"type\", \"args\"?}], \"signals\"?}]` (or @file): a tag places one by a call, and its file prints its tree; a param of type \"slot\" is filled with markup (<slot:name>), args the values a scoped slot passes; signals are the component's own")
	methodList := fs.String("methods", "", "the page's computed methods, comma-separated `names`: markup may call them, {crumbs()}; name:html is one returning markup the page trusts, which a component's markup prop takes")
	kit := fs.Bool("kit", false, "print the ui kit's schema: the components <ui.…> tags render and their props")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *kit {
		_, err := stdout.Write(host.KitSchema())
		return err
	}
	usage := errors.New("usage: vuka ir [-compact] [-components dir] [-islands dir] [-layout | -head] [-signals a,b] [-imports name=path,…] [-methods a,b] [-live json] [-context json|@file [-state a,b]] [file.vuka.html] | vuka ir [-compact] -text template… | vuka ir -kit")
	stateSet := false
	fs.Visit(func(f *flag.Flag) { stateSet = stateSet || f.Name == "state" })
	hctx, err := irContext(*ctxFlag, *stateFlag, stateSet, fs.Arg(0))
	if err != nil {
		return err
	}
	if fs.NArg() > 1 || fs.NArg() == 1 && !strings.HasSuffix(fs.Arg(0), ".vuka.html") {
		return usage
	}
	if texts.set {
		if fs.NArg() > 0 || *layout || *head {
			return usage
		}
		return textIR(texts.list, *compact, stdout)
	}
	if *head {
		if *layout {
			return usage
		}
		return headIR(fs, *compact, stdout, usage)
	}
	signals, err := signalNames(*sigList)
	if err != nil {
		return err
	}
	imports, err := importNames(*importList)
	if err != nil {
		return err
	}
	if len(imports) > 0 && (*layout || fs.NArg() == 0) {
		return errors.New("vuka ir: -imports names a page's imports: a layout or a component has none")
	}
	methods, htmlMethods, err := methodNames(*methodList)
	if err != nil {
		return err
	}
	if len(methods) > 0 && (*layout || fs.NArg() == 0) {
		return errors.New("vuka ir: -methods names a page's computed methods: a layout or a component has none")
	}
	if len(signals) > 0 && (*layout || fs.NArg() == 0) {
		return errors.New("vuka ir: -signals names a page's signals: a layout or a component has none")
	}
	if *layout {
		return layoutIR(fs, *compact, stdout, usage, hctx)
	}
	indent := "  "
	if *compact {
		indent = ""
	}
	file := ""
	if fs.NArg() == 1 {
		file = filepath.Clean(fs.Arg(0))
	}
	dir := *compDir
	if dir == "" {
		start := "."
		if file != "" {
			start = filepath.Dir(file)
		}
		dir = findComponents(start)
	}
	if file == "" && dir == "" {
		return usage
	}
	comps, err := readTemplates(dir)
	if err != nil {
		return err
	}
	live, err := liveNames(*liveList, comps)
	if err != nil {
		return err
	}
	var pages []transpile.HostTemplate
	inComps := false
	if file != "" {
		for _, c := range comps {
			if sameFile(c.Name, file) {
				inComps = true
			}
		}
		if !inComps {
			src, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			pages = append(pages, transpile.HostTemplate{Name: file, Src: src, Signals: signals, Imports: imports, Methods: methods, HTMLMethods: htmlMethods})
		}
	}
	if inComps && len(signals) > 0 {
		return errors.New("vuka ir: -signals names a page's signals: a layout or a component has none (a live component's are its -live entry's \"signals\")")
	}
	islands, err := irIslands(*islandsDir, file)
	if err != nil {
		return err
	}
	b, err := transpile.EmitHostContextIslands(pages, comps, hctx, islands)
	if err != nil {
		return err
	}
	var out []byte
	switch {
	case file == "":
		out, err = hostir.MarshalComponents(b.Components, indent)
	case inComps:
		name := transpile.HostComponentName(file)
		if live[name] {
			out, err = hostir.Marshal(b.Pages[filepath.Clean(file)], indent)
			break
		}
		for _, c := range b.Components {
			if c.Name == name {
				out, err = hostir.MarshalComponent(c, indent)
			}
		}
	default:
		out, err = hostir.Marshal(b.Pages[file], indent)
	}
	if err != nil {
		return err
	}
	_, err = stdout.Write(out)
	return err
}

// layoutIR prints a layout's tree: the one file, compiled by
// transpile.EmitLayoutIR.
func layoutIR(fs *flag.FlagSet, compact bool, stdout io.Writer, usage error, hctx *transpile.HostContext) error {
	if fs.NArg() != 1 {
		return usage
	}
	src, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	tree, err := transpile.EmitLayoutIRContext(filepath.Clean(fs.Arg(0)), src, hctx)
	if err != nil {
		return err
	}
	indent := "  "
	if compact {
		indent = ""
	}
	out, err := hostir.Marshal(tree, indent)
	if err != nil {
		return err
	}
	_, err = stdout.Write(out)
	return err
}

// findComponents is the components directory nearest dir: dir itself when
// it is one, else one in dir or a directory above it; "" when there is
// none.
func findComponents(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	if filepath.Base(abs) == "components" {
		return dir
	}
	for d := dir; ; d = filepath.Join(d, "..") {
		c := filepath.Join(d, "components")
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
		a, err := filepath.Abs(d)
		if err != nil || filepath.Dir(a) == a {
			return ""
		}
	}
}

// readTemplates is every .vuka.html under dir; none when dir is "".
func readTemplates(dir string) ([]transpile.HostTemplate, error) {
	if dir == "" {
		return nil, nil
	}
	var out []transpile.HostTemplate
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != dir && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".vuka.html") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out = append(out, transpile.HostTemplate{Name: filepath.Clean(path), Src: src})
		return nil
	})
	return out, err
}

// irContext is the template variables -context gives (JSON, or @file of
// it), with the page file's fields -state gives (stateSet: given, perhaps
// empty — a page with no fields); nil without -context.
func irContext(ctxFlag, stateFlag string, stateSet bool, file string) (*transpile.HostContext, error) {
	if ctxFlag == "" {
		if stateSet {
			return nil, errors.New("vuka ir: -state goes with -context")
		}
		return nil, nil
	}
	src := []byte(ctxFlag)
	if strings.HasPrefix(ctxFlag, "@") {
		b, err := os.ReadFile(ctxFlag[1:])
		if err != nil {
			return nil, err
		}
		src = b
	}
	hc := &transpile.HostContext{}
	d := json.NewDecoder(bytes.NewReader(src))
	d.DisallowUnknownFields()
	if err := d.Decode(&hc.Vars); err != nil {
		return nil, fmt.Errorf("vuka ir: -context: a list of {\"name\", \"fields\", \"personal\"}: %v", err)
	}
	if err := hostir.CheckContext(hc.Vars); err != nil {
		return nil, fmt.Errorf("vuka ir: -context: %v", err)
	}
	if stateSet && file != "" {
		var fields []string
		for _, f := range strings.Split(stateFlag, ",") {
			if f = strings.TrimSpace(f); f != "" {
				fields = append(fields, f)
			}
		}
		hc.State = map[string][]string{filepath.Clean(file): fields}
	}
	return hc, nil
}

// signalNames is -signals' names: comma-separated identifiers, each once.
func signalNames(list string) ([]string, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	var out []string
	seen := map[string]bool{}
	for _, n := range strings.Split(list, ",") {
		n = strings.TrimSpace(n)
		if !token.IsIdentifier(n) {
			return nil, fmt.Errorf("vuka ir: -signals: %q isn't a field's name", n)
		}
		if seen[n] {
			return nil, fmt.Errorf("vuka ir: -signals: %s twice", n)
		}
		seen[n] = true
		out = append(out, n)
	}
	return out, nil
}

// importNames is -imports' modules: comma-separated name=path, or a bare
// path named by its last element, each name once.
func importNames(list string) (map[string]string, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	out := map[string]string{}
	for _, item := range strings.Split(list, ",") {
		name, path, named := strings.Cut(strings.TrimSpace(item), "=")
		if !named {
			path = name
			name = path[strings.LastIndexAny(path, "./")+1:]
		}
		if !token.IsIdentifier(name) || strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("vuka ir: -imports: %q isn't a name=path", item)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("vuka ir: -imports: %s twice", name)
		}
		out[name] = strings.TrimSpace(path)
	}
	return out, nil
}

// liveNames marks the templates of comps that -live names as live
// components, each with its declared props, and returns their names.
func liveNames(arg string, comps []transpile.HostTemplate) (map[string]bool, error) {
	if strings.TrimSpace(arg) == "" {
		return nil, nil
	}
	src := []byte(arg)
	if strings.HasPrefix(arg, "@") {
		b, err := os.ReadFile(arg[1:])
		if err != nil {
			return nil, err
		}
		src = b
	}
	var list []struct {
		Name   string `json:"name"`
		Params []struct {
			Name string `json:"name"`
			Type string `json:"type"`
			// Args is a "slot" param's: absent, a slot of markup (a
			// vuka.Node field); a number, a scoped slot passing that many
			// values (a func returning one), the caller's let names.
			Args *int `json:"args"`
		} `json:"params"`
		// Signals are the component's own browser state, as a page's -signals.
		Signals []string `json:"signals"`
	}
	d := json.NewDecoder(bytes.NewReader(src))
	d.DisallowUnknownFields()
	if err := d.Decode(&list); err != nil {
		return nil, fmt.Errorf("vuka ir: -live: a list of {\"name\", \"params\"}: %v", err)
	}
	out := map[string]bool{}
	for _, l := range list {
		found := false
		for i := range comps {
			if transpile.HostComponentName(comps[i].Name) != l.Name {
				continue
			}
			found = true
			comps[i].Live = true
			comps[i].Signals = l.Signals
			comps[i].Params = []transpile.HostParam{}
			for _, p := range l.Params {
				hp := transpile.HostParam{Name: p.Name, Type: p.Type}
				switch {
				case p.Type == "slot" && p.Args == nil:
					hp.Slot = &transpile.HostSlot{Kind: 'n'}
				case p.Type == "slot" && *p.Args >= 0:
					hp.Slot = &transpile.HostSlot{Kind: 'f', Args: *p.Args}
				case p.Type == "slot":
					return nil, fmt.Errorf("vuka ir: -live: %s.%s: a slot's args is the number of values it passes, 0 or more", l.Name, p.Name)
				case p.Args != nil:
					return nil, fmt.Errorf("vuka ir: -live: %s.%s: args is a slot's (type \"slot\"), not a %s param's", l.Name, p.Name, p.Type)
				}
				comps[i].Params = append(comps[i].Params, hp)
			}
		}
		if !found {
			return nil, fmt.Errorf("vuka ir: -live: no component %s in the build's components", l.Name)
		}
		out[l.Name] = true
	}
	return out, nil
}

// methodNames is -methods' names: comma-separated identifiers, each once,
// and the ones written name:html, whose result is markup the page trusts.
func methodNames(list string) (names, html []string, err error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil, nil
	}
	seen := map[string]bool{}
	for _, n := range strings.Split(list, ",") {
		n = strings.TrimSpace(n)
		n, kind, typed := strings.Cut(n, ":")
		if !token.IsIdentifier(n) {
			return nil, nil, fmt.Errorf("vuka ir: -methods: %q isn't a method's name", n)
		}
		if typed && kind != "html" {
			return nil, nil, fmt.Errorf("vuka ir: -methods: %s:%s: a method's result is marked :html (markup the page trusts) or not at all", n, kind)
		}
		if seen[n] {
			return nil, nil, fmt.Errorf("vuka ir: -methods: %s twice", n)
		}
		seen[n] = true
		names = append(names, n)
		if typed {
			html = append(html, n)
		}
	}
	return names, html, nil
}
