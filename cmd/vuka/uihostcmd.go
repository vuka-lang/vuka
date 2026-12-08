package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// vuka ui in a host project: an app whose pages a host in another language
// serves (a Python app: vuka.toml and pages/, no go.mod). vuka ui init
// writes the design tokens and [ui] as for a Go app, and no cn.go: a host
// template's class list, class={…}, is merged by the engine, as
// ui.MergeClasses merges. vuka ui add writes each component as a template
// component (uihost.go), converted from the registry's Go component, into
// the components directory, components/ui by default: its tags are named
// by the directory, <ui.Button>, and an app's component of a kit
// component's name is the one its pages get.

// hostUICmd is vuka ui's init, add and diff in a host project.
func hostUICmd(sub, root string, f *uiFlags, w io.Writer) error {
	f.host = true
	switch sub {
	case "init":
		if len(f.pos) > 0 {
			return fmt.Errorf("vuka ui init takes no arguments (vuka ui add %s adds components)", strings.Join(f.pos, " "))
		}
		return uiInit(root, "", f, w)
	case "add":
		if len(f.pos) == 0 {
			return errors.New("usage: vuka ui add [-f] [--dry-run] <component…> (vuka ui list lists them)")
		}
		return hostUIAdd(root, f, w)
	case "diff":
		return hostUIDiff(root, f, w)
	case "theme":
		return uiThemeCmd(root, f, w)
	}
	return fmt.Errorf("vuka ui %s: a host project's components are template components; vuka ui %s is a Go app's", sub, sub)
}

// hostDir is the [ui] of a host project's init: its components' directory
// (components/ui unless --dir), its package the directory's name, as a
// host build names a template component.
func hostDir(cfg *uiConfig, f *uiFlags, had bool) error {
	if !had {
		cfg.Dir = "components/ui"
	}
	if f.setDir {
		cfg.Dir = filepath.ToSlash(filepath.Clean(f.dir))
	}
	base := path.Base(cfg.Dir)
	if f.setPkg && f.pkg != base {
		return fmt.Errorf("vuka ui init: --package %s: a host project's components are named by their directory, %s (<%s.Button>): give --dir another to name them otherwise", f.pkg, cfg.Dir, base)
	}
	if !goPackageName.MatchString(base) {
		return fmt.Errorf("vuka ui init: --dir %s: its name, which names the components' tags, is lower case letters and digits", cfg.Dir)
	}
	cfg.Package = base
	return nil
}

// hostUIAdd is vuka ui add in a host project.
func hostUIAdd(root string, f *uiFlags, w io.Writer) error {
	own, libs, err := splitLibArgs(f.pos)
	if err != nil {
		return err
	}
	if len(libs) > 0 {
		return fmt.Errorf("vuka ui add: %s is a templ library's: its components are Go packages, which a host project's pages don't import", libs[0].name)
	}
	cfg, ok, err := readUIConfig(root)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("vuka ui add: vuka.toml has no [ui]: run vuka ui init first, which writes the design tokens the components are drawn with")
	}
	reg, err := openRegistry(f, cfg, root)
	if err != nil {
		return err
	}
	items, err := reg.resolve("add", own)
	if err != nil {
		return err
	}
	if items, err = reg.fetch(items); err != nil {
		return err
	}
	out := &uiWriter{root: root, dryRun: f.dryRun}
	if reg.note != "" {
		out.note("%s", reg.note)
	}
	asked := map[string]bool{}
	for _, n := range own {
		asked[strings.ToLower(n)] = true
	}
	for _, it := range items {
		files, err := hostFiles(reg, cfg, it)
		if err != nil {
			return err
		}
		for _, hf := range files {
			have, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(hf.rel)))
			switch {
			case errors.Is(err, os.ErrNotExist):
				out.write(hf.rel, hf.src, "")
			case err != nil:
				return err
			case bytes.Equal(have, hf.src):
				if asked[it.Name] {
					out.note("%s is up to date", hf.rel)
				}
			case asked[it.Name] && f.force:
				out.write(hf.rel, hf.src, "")
			case asked[it.Name]:
				out.differs(hf.rel, have, hf.src)
			default:
				out.note("%s is yours, differing from the registry's (vuka ui diff %s shows how)", hf.rel, it.Name)
			}
		}
	}
	if err := out.commit(w); err != nil {
		return err
	}
	switch {
	case len(out.differ) == 0 || f.dryRun:
	case len(out.differ) == 1:
		return fmt.Errorf("vuka ui add: %s differs from the registry's (the difference is above); -f overwrites it", out.differ[0])
	default:
		return fmt.Errorf("vuka ui add: %s differ from the registry's (the differences are above); -f overwrites them", strings.Join(out.differ, ", "))
	}
	if !f.dryRun && len(out.files) > 0 {
		fmt.Fprintf(w, "\nUse them as tags on any page (each param may be left out):\n\n")
		for _, n := range own {
			if ex := hostUIExample[strings.ToLower(n)]; ex != "" {
				fmt.Fprintf(w, "\t%s\n", strings.ReplaceAll(strings.ReplaceAll(ex, "<ui.", "<"+cfg.Package+"."), "</ui.", "</"+cfg.Package+"."))
			}
		}
	}
	return nil
}

// hostUIExample is a line using each component on a host page.
var hostUIExample = map[string]string{
	"button": `<ui.Button variant="outline" class="w-full">Save</ui.Button>`,
	"badge":  `<ui.Badge variant="secondary">Draft</ui.Badge>`,
	"card":   `<ui.Card title="Team" description="Who can see this.">…</ui.Card>`,
	"alert":  `<ui.Alert variant="destructive" title="Payment failed">…</ui.Alert>`,
	"input":  `<ui.Input id="email" name="email" type="email" />`,
	"label":  `<ui.Label for="email">Email</ui.Label>`,

	"dialog":        `<ui.Dialog show={open} title="Add scale">…</ui.Dialog>`,
	"dropdown-menu": `<ui.DropdownMenu show={menu}><slot:trigger>Options</slot:trigger><ui.DropdownItem onClick={Edit()}>Edit</ui.DropdownItem></ui.DropdownMenu>`,
	"tabs":          `<ui.Tabs><ui.TabsList><ui.TabsTrigger value={tab} name="account">Account</ui.TabsTrigger></ui.TabsList><ui.TabsContent value={tab} name="account">…</ui.TabsContent></ui.Tabs>`,
}

// hostFile is a file of a component as a host project gets it.
type hostFile struct {
	rel string
	src []byte
}

// hostFiles are an item's files converted for a host project: its
// template components. The class merge (cn) is the engine's, so it has
// none; an item with Go code beyond its components', or a component the
// conversion can't express, has no host copy yet, and says why.
func hostFiles(reg *registry, cfg uiConfig, it *registryItem) ([]hostFile, error) {
	if it.Name == "cn" {
		return nil, nil
	}
	if len(it.Host) > 0 {
		return hostCopies(reg, cfg, it)
	}
	for _, file := range it.Files {
		if _, name, _ := strings.Cut(file.Path, "/"); !strings.HasSuffix(name, ".vuka.html") {
			return nil, fmt.Errorf("vuka ui add: %s has no copy for a host project yet: it has Go code of its own (%s)", it.Name, name)
		}
	}
	var out []hostFile
	for _, file := range it.Files {
		_, name, _ := strings.Cut(file.Path, "/")
		src, err := reg.file(file)
		if err != nil {
			return nil, err
		}
		conv, err := hostComponent(name, withPackage(src, reg.Package, cfg.Package))
		if err != nil {
			return nil, fmt.Errorf("vuka ui add: %s has no copy for a host project yet: %s: %v", it.Name, name, err)
		}
		out = append(out, hostFile{rel: path.Join(cfg.Dir, name), src: conv.src})
	}
	return out, nil
}

// hostCopies are an item's host templates, written for a host project as
// they are: a tag of another registry component, <design.Button> there,
// names the project's directory here; the kit's, <ui.Teleport>, stays.
func hostCopies(reg *registry, cfg uiConfig, it *registryItem) ([]hostFile, error) {
	var out []hostFile
	for _, file := range it.Host {
		src, err := reg.file(file)
		if err != nil {
			return nil, err
		}
		src = bytes.ReplaceAll(src, []byte("<"+reg.Package+"."), []byte("<"+cfg.Package+"."))
		src = bytes.ReplaceAll(src, []byte("</"+reg.Package+"."), []byte("</"+cfg.Package+"."))
		out = append(out, hostFile{rel: path.Join(cfg.Dir, path.Base(file.Path)), src: src})
	}
	return out, nil
}

// hostUIDiff is vuka ui diff in a host project: the app's components
// against the registry's, converted as vuka ui add converts them.
func hostUIDiff(root string, f *uiFlags, w io.Writer) error {
	cfg, ok, err := readUIConfig(root)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("vuka ui diff: vuka.toml has no [ui]: run vuka ui init first")
	}
	reg, err := openRegistry(f, cfg, root)
	if err != nil {
		return err
	}
	names := f.pos
	if len(names) == 0 {
		names = reg.components()
	}
	items, err := reg.resolve("diff", names)
	if err != nil {
		return err
	}
	if items, err = reg.fetch(items); err != nil {
		return err
	}
	var differ, same []string
	for _, it := range items {
		files, err := hostFiles(reg, cfg, it)
		if err != nil {
			if len(f.pos) == 0 {
				continue // no host copy: not the app's either
			}
			return err
		}
		for _, hf := range files {
			have, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(hf.rel)))
			switch {
			case errors.Is(err, os.ErrNotExist):
				continue
			case err != nil:
				return err
			case bytes.Equal(have, hf.src):
				if !slices.Contains(same, it.Name) {
					same = append(same, it.Name)
				}
			default:
				w.Write(unifiedText(hf.rel, have, hf.src))
				if !slices.Contains(differ, it.Name) {
					differ = append(differ, it.Name)
				}
			}
		}
	}
	switch {
	case len(differ) > 0:
		fmt.Fprintf(w, "\nvuka ui add -f %s takes the registry's\n", strings.Join(differ, " "))
	case len(same) > 0:
		fmt.Fprintf(w, "%s: the same as the registry's\n", strings.Join(same, ", "))
	default:
		fmt.Fprintln(w, "the app has none of the registry's components")
	}
	return nil
}
