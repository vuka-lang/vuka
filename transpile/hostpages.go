package transpile

import (
	"strings"
	"unicode"
)

// A host app's pages tree (the embed package's Pages or Dir): pages at
// its root and below, the templates under components/, layouts/ (with
// layouts/head.vuka.html, the document's head) and errors/ beside them.
// A page's markup pairs with the page struct of the host app's Go by
// HostPageKey: the file's path and the type's name, normalized alike.

// HostTreeRole is what a template is in a host app's pages tree.
type HostTreeRole int

const (
	HostTreePage HostTreeRole = iota
	HostTreeComponent
	HostTreeLayout
	HostTreeHead
	HostTreeError
)

// IsFolderLayout reports a folder's own layout, _layout.vuka.html: it wraps
// the pages of its folder and below.
func IsFolderLayout(rel string) bool {
	return rel == "_layout.vuka.html" || strings.HasSuffix(rel, "/_layout.vuka.html")
}

// FolderLayoutName is the layout name of the folder layout at rel (without
// .vuka.html): a layout's name has letters, digits, _, - and /, so a route
// group's parentheses are group_: (admin)/_layout is _layout/group_admin.
func FolderLayoutName(rel string) string {
	dir := strings.TrimSuffix(strings.TrimSuffix(rel, "_layout"), "/")
	if dir == "" {
		return "_layout"
	}
	parts := strings.Split(dir, "/")
	for i, p := range parts {
		if len(p) > 2 && p[0] == '(' && p[len(p)-1] == ')' {
			parts[i] = "group_" + p[1:len(p)-1]
		}
		parts[i] = strings.NewReplacer("[", "param_", "]", "", ".", "").Replace(parts[i])
	}
	return "_layout/" + strings.Join(parts, "/")
}

// HostTreeRoleOf is the role of the template at rel, its slash-separated
// path in the pages tree.
func HostTreeRoleOf(rel string) HostTreeRole {
	switch {
	case rel == "layouts/head.vuka.html":
		return HostTreeHead
	case strings.HasPrefix(rel, "layouts/"), IsFolderLayout(rel):
		return HostTreeLayout
	case strings.HasPrefix(rel, "components/"):
		return HostTreeComponent
	case strings.HasPrefix(rel, "errors/"):
		return HostTreeError
	}
	return HostTreePage
}

// HostPageKey normalizes a page's markup path (without .vuka.html) or its
// struct type's name for the pairing: letters and digits, lowercased —
// rooms/view, RoomsView and order-row all become one key, since the file's
// name can't say where the type's words break.
func HostPageKey(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch r {
		case '/', '-', '_', '.', '[', ']':
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// HostPageShortKey is HostPageKey of the page's markup path without its
// [param] segments, for a path that has any ("" when it has none): the
// route's parameters are no part of what a page is called, so
// [id]/edit pairs with Edit as well as with IDEdit (HostPageKey's).
func HostPageShortKey(name string) string {
	segs := strings.Split(name, "/")
	keep := segs[:0:0]
	for _, seg := range segs {
		if strings.HasPrefix(seg, "[") && strings.HasSuffix(seg, "]") {
			continue
		}
		keep = append(keep, seg)
	}
	if len(keep) == len(segs) {
		return ""
	}
	return HostPageKey(strings.Join(keep, "/"))
}

// HostFileRouteName is the name a page file's route has with none declared, as
// full vuka names folder routes: the segments joined with dots, an index
// the folder's own, a [param] its name; the tree's own index is "index".
func HostFileRouteName(file string) string {
	var segs []string
	parts := strings.Split(file, "/")
	for i, seg := range parts {
		switch {
		case HostIsGroup(seg):
			continue
		case seg == "index" && i == len(parts)-1 && len(parts) > 1:
			continue
		case strings.HasPrefix(seg, "[...") && strings.HasSuffix(seg, "]"):
			seg = seg[4 : len(seg)-1]
		case strings.HasPrefix(seg, "[") && strings.HasSuffix(seg, "]"):
			seg = seg[1 : len(seg)-1]
		}
		segs = append(segs, seg)
	}
	return strings.Join(segs, ".")
}

// HostIsGroup reports a route group's folder, (admin): it holds pages that share
// what the folder declares, and adds nothing to their URLs or names.
func HostIsGroup(seg string) bool {
	return len(seg) > 2 && seg[0] == '(' && seg[len(seg)-1] == ')'
}

// HostFilePrivate reports a path with a private folder or file, _parts: a partial
// of its neighbours, no route.
func HostFilePrivate(file string) bool {
	for _, seg := range strings.Split(file, "/") {
		if strings.HasPrefix(seg, "_") {
			return true
		}
	}
	return false
}

// HostFileRoute is the path a page file at file (no extension) serves.
func HostFileRoute(file string) string {
	var segs []string
	for i, seg := range strings.Split(file, "/") {
		switch {
		case HostIsGroup(seg):
			continue
		case seg == "index" && i == strings.Count(file, "/"):
			continue
		case strings.HasPrefix(seg, "[...") && strings.HasSuffix(seg, "]"):
			seg = "{" + seg[4:len(seg)-1] + "...}"
		case strings.HasPrefix(seg, "[") && strings.HasSuffix(seg, "]"):
			seg = "{" + seg[1:len(seg)-1] + "}"
		}
		segs = append(segs, seg)
	}
	return "/" + strings.Join(segs, "/")
}
