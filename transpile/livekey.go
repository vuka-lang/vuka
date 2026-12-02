package transpile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"reflect"
	"strings"
)

// A live component declares the key its broadcast renders are shared by on
// the embed that makes it live:
//
//	type Chat struct {
//		ui.Live{Key: Room}
//		Room string
//	}
//
// The braces are not Go: they are cut from the struct, which embeds ui.Live
// as before, and the type gets the method the runtime asks for (generated,
// never written into the source):
//
//	func (p *Chat) BroadcastKey() string { return p.Room }
//
// Key is string literals and the struct's own exported string or integer
// fields, joined with +. Key: "" shares one render among everyone on the
// same URL. The settings are a reserved surface: a word other than Key is an
// error, so a later setting never passes silently through an older compiler.

// liveSettings are the words a ui.Live{…} literal may set.
var liveSettings = []string{"Key"}

// liveLit is a ui.Live{…} literal embedded in a named struct.
type liveLit struct {
	typ       string   // the struct
	tnames    []string // its type parameters' names
	embed     string   // the embed as written: ui.Live
	embedOff  int
	open, end int      // the literal's braces: src[open:end]
	key       ast.Expr // Key's value, positioned at keyBase
	keyBase   int      // the src offset of the parsed text's offset 0
	done      bool
}

// findLiveLits finds, in src, the literals written after an embedded field
// of a named struct (ui.Live{…}): what no Go struct can hold. Struct
// bodies are Go, so their tokens are read; nothing else is.
func findLiveLits(src []byte) []*liveLit {
	toks := scanTokens(src)
	var out []*liveLit
	for i, t := range toks {
		if t.tok != token.LBRACE || i == 0 || toks[i-1].tok != token.STRUCT {
			continue
		}
		name, _, names, ok := namedStruct(src, toks, i-1, true)
		if !ok {
			continue
		}
		depth, prev := 0, token.LBRACE
		for k := i + 1; k < len(toks); k++ {
			tk := toks[k]
			if tk.tok == token.COMMENT {
				continue
			}
			p := prev
			prev = tk.tok
			switch {
			case isOpen(tk.tok):
				depth++
				continue
			case isClose(tk.tok):
				if depth--; depth < 0 {
					k = len(toks)
				}
				continue
			}
			if depth != 0 || tk.tok != token.IDENT || p != token.LBRACE && p != token.SEMICOLON {
				continue
			}
			// A field's start at the struct's own level: Name{, or pkg.Name{.
			j := k + 1
			if j+1 < len(toks) && toks[j].tok == token.PERIOD && toks[j+1].tok == token.IDENT {
				j += 2
			}
			if j >= len(toks) || toks[j].tok != token.LBRACE {
				continue
			}
			end, closeEnd, ok := matchClose(toks, j)
			if !ok {
				continue
			}
			out = append(out, &liveLit{typ: name, tnames: names, embed: string(src[tk.off:toks[j].off]), embedOff: tk.off, open: toks[j].off, end: closeEnd})
			k, prev = end-1, token.RBRACE
		}
	}
	return out
}

// embedName is the embedded type's name: Live for ui.Live.
func (l *liveLit) embedName() string { return l.embed[strings.LastIndex(l.embed, ".")+1:] }

// blankLiveLits is src with every ui.Live{…} literal's braces and settings
// spaces, newlines kept: the struct is Go at the same offsets.
func blankLiveLits(src []byte) []byte {
	lits := findLiveLits(src)
	if len(lits) == 0 {
		return src
	}
	out := append([]byte(nil), src...)
	for _, l := range lits {
		for i := l.open; i < l.end; i++ {
			if out[i] != '\n' && out[i] != '\r' {
				out[i] = ' '
			}
		}
	}
	return out
}

// scanLiveLits finds f's ui.Live{…} literals, cuts them from its struct
// and reads their settings, reporting what isn't one.
func (f *fileState) scanLiveLits(errs *ErrorList) {
	for _, l := range findLiveLits(f.src) {
		f.fixed = append(f.fixed, edit{start: l.open, end: l.end})
		if l.embedName() != "Live" {
			errs.add("E0315", f.at(l.open), "%s takes no settings: only ui.Live's braces declare a broadcast key", l.embed).
				help("embed ui.Live{Key: …} in place of %s, or drop the braces", l.embed).Len = l.end - l.open
			continue
		}
		if l.readSettings(f, errs) {
			f.liveLits = append(f.liveLits, l)
		}
	}
}

// readSettings reads l's settings: Key: value, once. It reports whether
// they are well formed.
func (l *liveLit) readSettings(f *fileState, errs *ErrorList) bool {
	text := string(f.src[l.open:l.end])
	fset := token.NewFileSet()
	x, err := parser.ParseExprFrom(fset, "", "T"+text, 0)
	l.keyBase = l.open - 1
	at := func(n ast.Node) int { return l.keyBase + fset.Position(n.Pos()).Offset }
	lit, ok := x.(*ast.CompositeLit)
	if err != nil || !ok {
		errs.add("E0313", f.at(l.open), "can't read %s%s: its settings are written Key: value", l.embed, text).
			help(`write %s{Key: ""} to share one render on a URL, or %s{Key: Field} to split it by a field`, l.embed, l.embed).Len = l.end - l.open
		return false
	}
	if len(lit.Elts) == 0 {
		errs.add("E0313", f.at(l.open), "%s{} sets nothing: write the key its renders are shared by", l.embed).
			help(`%s{Key: ""} shares one render among everyone on the same URL; embed %s alone to share none`, l.embed, l.embed).Len = l.end - l.open
		return false
	}
	ok = true
	for _, el := range lit.Elts {
		kv, isKV := el.(*ast.KeyValueExpr)
		var word *ast.Ident
		if isKV {
			word, _ = kv.Key.(*ast.Ident)
		}
		switch {
		case word == nil:
			errs.add("E0313", f.at(at(el)), "%s's settings are written Key: value", l.embed).
				help(`write %s{Key: …}`, l.embed)
			ok = false
		case word.Name != "Key":
			e := errs.add("E0313", f.at(at(word)), "%s has no setting %s; its settings are %s", l.embed, word.Name, strings.Join(liveSettings, ", "))
			e.Len = len(word.Name)
			if s := closestName(word.Name, liveSettings); s != "" {
				e.suggest(s)
			}
			ok = false
		case l.key != nil:
			errs.add("E0313", f.at(at(word)), "%s sets Key twice", l.embed).Len = len(word.Name)
			ok = false
		default:
			l.key = kv.Value
			if bad := badKeyPart(kv.Value); bad != nil {
				errs.add("E0314", f.at(at(bad)), "Key is string literals and %s's own fields joined with +, and %s is neither", l.typ, f.src[at(bad):l.keyBase+fset.Position(bad.End()).Offset]).
					help("compute the key in a method of its own, func (p *%s) BroadcastKey() string, and drop Key", l.typ).Len = int(bad.End() - bad.Pos())
				ok = false
			}
		}
	}
	return ok
}

// badKeyPart is the first part of a Key's value that is no string literal,
// name or + of them.
func badKeyPart(x ast.Expr) ast.Expr {
	switch x := x.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			return nil
		}
	case *ast.Ident:
		return nil
	case *ast.ParenExpr:
		return badKeyPart(x.X)
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			if b := badKeyPart(x.X); b != nil {
				return b
			}
			return badKeyPart(x.Y)
		}
	}
	return x
}

// lowerLiveKeys writes each ui.Live{Key: …}'s BroadcastKey method once the
// package is type-checked: the names in Key resolve to the struct's fields.
// It reports whether it wrote any.
func (e *engine) lowerLiveKeys() bool {
	if e.pkg == nil {
		return false
	}
	wrote := false
	for _, f := range e.vuka {
		written := false
		for _, l := range f.liveLits {
			if l.done {
				continue
			}
			l.done = true
			if body, ok := e.liveKeyBody(f, l); ok {
				e.writeLiveKey(f, l, body)
				written = true
			}
		}
		if written {
			f.makeTrailer(e.bare)
			wrote = true
		}
	}
	return wrote
}

// liveKeyBody is the Go l's method returns, reporting what keeps it from
// being one.
func (e *engine) liveKeyBody(f *fileState, l *liveLit) (string, bool) {
	tn, _ := e.pkg.Scope().Lookup(l.typ).(*types.TypeName)
	if tn == nil {
		// A local type; a package-level one is missing only when its own
		// declaration doesn't compile, which Go reports.
		if !e.declared[l.typ] {
			e.errs.add("E0315", f.at(l.open), "%s{…} declares a method on %s, and only a package-level type has methods", l.embed, l.typ).
				help("declare %s at package level, or embed %s alone", l.typ, l.embed)
		}
		return "", false
	}
	named, _ := tn.Type().(*types.Named)
	if named == nil {
		return "", false
	}
	st, _ := named.Underlying().(*types.Struct)
	if st == nil {
		return "", false
	}
	var fields []*types.Var
	var tags []string
	embedsLive := false
	for i := range st.NumFields() {
		v := st.Field(i)
		if v.Embedded() {
			if v.Name() == "Live" && isLiveType(v.Type()) {
				embedsLive = true
			}
			continue
		}
		fields, tags = append(fields, v), append(tags, st.Tag(i))
	}
	if !embedsLive {
		e.errs.add("E0315", f.at(l.embedOff), "%s{…} declares a broadcast key, and %s is not the ui package's Live", l.embed, l.embed).
			help("embed ui.Live{Key: …}").Len = len(l.embed)
		return "", false
	}
	for i := range named.NumMethods() {
		if m := named.Method(i); m.Name() == "BroadcastKey" {
			e.errs.add("E0316", f.at(l.open), "%s declares its broadcast key twice: in %s{Key: …} and in its method BroadcastKey", l.typ, l.embed).
				help("keep the method for a key the literal can't write and drop the braces, or drop the method").Related = []token.Position{e.objPos(m.Pos())}
			return "", false
		}
	}
	var eligible []string
	for _, v := range fields {
		if v.Exported() && keyKind(v.Type()) != 0 {
			eligible = append(eligible, v.Name())
		}
	}
	ok := true
	var lower func(x ast.Expr) string
	lower = func(x ast.Expr) string {
		switch x := x.(type) {
		case *ast.BasicLit:
			return x.Value
		case *ast.ParenExpr:
			return "(" + lower(x.X) + ")"
		case *ast.BinaryExpr:
			return lower(x.X) + " + " + lower(x.Y)
		case *ast.Ident:
			pos := f.at(l.keyBase + int(x.Pos()) - 1)
			for i, v := range fields {
				if v.Name() != x.Name {
					continue
				}
				kind := keyKind(v.Type())
				switch {
				case !v.Exported():
					e.errs.add("E0314", pos, "Key names %s, an unexported field of %s: a key is made of the fields a page is given", x.Name, l.typ).
						help("export it, or compute the key in a method BroadcastKey").Len = len(x.Name)
					ok = false
				case kind == 0:
					e.errs.add("E0314", pos, "Key names %s, a %s field: a key's fields are strings or integers", x.Name, e.display(v.Type())).
						help("compute the key in a method of its own, func (p *%s) BroadcastKey() string", l.typ).Len = len(x.Name)
					ok = false
				default:
					if _, url := reflect.StructTag(tags[i]).Lookup("url"); url {
						w := &Error{Code: "W0315", Pos: pos, Len: len(x.Name),
							Msg:  x.Name + " is read from the URL (its url: tag), and the URL is already in a shared render's key",
							Help: "leave " + x.Name + " out of Key"}
						f.liveKeyWarns = append(f.liveKeyWarns, w)
					}
				}
				return liveKeyField(f, v, kind)
			}
			msg := "Key names %s, which is no field of %s"
			if len(eligible) > 0 {
				msg += "; its fields a key can name are " + strings.Join(eligible, ", ")
			}
			err := e.errs.add("E0314", pos, msg, x.Name, l.typ)
			err.Len = len(x.Name)
			if s := closestName(x.Name, eligible); s != "" {
				err.suggest(s)
			}
			ok = false
			return ""
		}
		return ""
	}
	body := lower(l.key)
	return body, ok
}

// keyKind is the kind of a field a key names: a string or an integer; 0
// for any other.
func keyKind(t types.Type) types.BasicKind {
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return 0
	}
	switch {
	case b.Kind() == types.String, b.Info()&types.IsInteger != 0:
		return b.Kind()
	}
	return 0
}

// liveKeyField is the field v of the method's receiver as a string.
func liveKeyField(f *fileState, v *types.Var, kind types.BasicKind) string {
	x := "p." + v.Name()
	switch {
	case kind == types.String:
		if b, ok := types.Unalias(v.Type()).(*types.Basic); ok && b.Kind() == types.String {
			return x
		}
		return "string(" + x + ")"
	case kind == types.Uint || kind == types.Uint8 || kind == types.Uint16 || kind == types.Uint32 || kind == types.Uint64 || kind == types.Uintptr:
		return f.importAs("strconv", "__vuka_strconv") + ".FormatUint(uint64(" + x + "), 10)"
	}
	return f.importAs("strconv", "__vuka_strconv") + ".FormatInt(int64(" + x + "), 10)"
}

// isLiveType reports whether t is a JSX target's Live: the ui package's,
// or another target's.
func isLiveType(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Name() != "Live" || n.Obj().Pkg() == nil {
		return false
	}
	p := n.Obj().Pkg()
	if p.Path() == uiImportPath {
		return true
	}
	_, ok = p.Scope().Lookup("VukaJSX").(*types.Const)
	return ok
}

// objPos is where an object of the package is declared, in its file as
// written.
func (e *engine) objPos(p token.Pos) token.Position {
	if f := e.fileOf(p); f != nil && f.vuka {
		return f.pos(f.off(p))
	}
	return e.fset.Position(p)
}

// writeLiveKey writes l's method into f's generated code.
func (e *engine) writeLiveKey(f *fileState, l *liveLit, body string) {
	w := &f.liveKeyGen
	recv := l.typ
	if len(l.tnames) > 0 {
		recv += "[" + strings.Join(l.tnames, ", ") + "]"
	}
	w.gen("\n", l.open)
	if !f.bare {
		w.gen(lineDirective(f.at(l.open)), l.open)
	}
	w.gen("func (p *"+recv+") BroadcastKey() string { return "+body+" }\n", l.open)
}
