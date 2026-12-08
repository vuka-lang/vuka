package transpile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Streams in a host build (vuka-lang/ui#151). A loop over a stream's
// Rows() that is the only content of its element, the container, compiles
// to the stream form, as the Go backend lowers it to the stream's Block:
// a Stream node last among the container's attributes, then a Rows node,
// its only content, whose row is one keyed element — the key rendering as
// data-vk-row, which the browser matches rows by.
//
//	<ul class="log">                          <ul class="log"{stream messages}>
//	  for _, m := range messages.Rows() {       {rows messages as m, key id:
//	    <li key={m.id}>{m.text}</li>              <li data-vk-row="{m.id}">{m.text}</li>}
//	  }                                       </ul>
//	</ul>
//
// The Go backend's checks hold: the loop is all the container holds and
// not inside another loop, a stream has one container (E0353), Rows() is
// read nowhere else (E0354), and a row is one element with a key (E0355).
// The host declares the field a stream in its manifest; the engine checks
// the two agree.

// streamContainer is the loop over a stream's Rows() an element holds
// alone, and the stream's name.
func (w *irWriter) streamContainer(el *jsxElem) (*jsxBlock, string) {
	var loop *jsxBlock
	for _, k := range el.kids {
		switch k := k.(type) {
		case *jsxText:
			if strings.TrimSpace(k.val) != "" {
				return nil, ""
			}
		case *jsxBlock:
			if loop != nil {
				return nil, ""
			}
			loop = k
		default:
			return nil, ""
		}
	}
	if loop == nil {
		return nil, ""
	}
	name, ok := w.streamHead(loop)
	if !ok {
		return nil, ""
	}
	return loop, name
}

// streamHead is the stream a loop ranges over the Rows() of.
func (w *irWriter) streamHead(n *jsxBlock) (string, bool) {
	if n.stmt || n.m != nil || n.sw || len(n.heads) == 0 {
		return "", false
	}
	m := streamHead.FindStringSubmatch(strings.TrimSpace(w.text(n.heads[0])))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// streamElement writes a stream's container: its element, the Stream node
// after its attributes, and the Rows node, its content.
func (w *irWriter) streamElement(b *irBuilder, el *jsxElem, loop *jsxBlock, name string) {
	head := loop.heads[0]
	switch {
	case w.comp || w.layout:
		w.unsupported(head.start, "a stream in a component's or a layout's template", "render the stream's container in the page whose state declares it")
		return
	case strings.Contains(name, "."):
		w.unfit(head.start, "E0318", "%s.Rows() can't be compiled for a host build: a stream is a field of the page's state, read by its bare name", name).
			Help = "range over the field's Rows(): for _, m := range messages.Rows() { … }"
		return
	case len(w.loops) > w.lets:
		w.errs.add("E0353", w.f.at(head.start), "the loop over %s.Rows() is inside another loop", name).
			Help = "render the stream's container once, outside any loop: the browser keeps one container's rows"
		return
	case w.streams[name]:
		w.errs.add("E0353", w.f.at(head.start), "%s.Rows() is ranged over twice", name).
			Help = "a stream has one container: render its rows in one loop"
		return
	}
	if w.streams == nil {
		w.streams = map[string]bool{}
	}
	w.streams[name] = true
	as, ok := w.streamItem(loop, name)
	if !ok {
		return
	}
	row, key := w.streamRow(loop, name, as)
	if row == nil {
		return
	}
	b.static("<" + el.tag)
	w.attrs(b, el)
	b.dyn(&hostir.Stream{P: hostir.Path{name}})
	b.static(">")
	node := &hostir.Rows{Over: hostir.Path{name}, As: as, Key: key}
	w.loops = append(w.loops, as)
	w.guard++
	body := &irBuilder{}
	w.element(body, row)
	w.loops, w.guard = w.loops[:len(w.loops)-1], w.guard-1
	node.Tree = body.tree()
	b.dyn(node)
	b.static("</" + el.tag + ">")
}

// streamItem is the name a stream's loop gives its row: for _, m := range
// messages.Rows().
func (w *irWriter) streamItem(loop *jsxBlock, name string) (string, bool) {
	head := loop.heads[0]
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(w.text(head)), "{"))
	file, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() {\n"+text+" {}\n}\n", 0)
	var rs *ast.RangeStmt
	if err == nil {
		body := file.Decls[0].(*ast.FuncDecl).Body.List
		if len(body) == 1 {
			rs, _ = body[0].(*ast.RangeStmt)
		}
	}
	var key, val *ast.Ident
	if rs != nil {
		key, _ = rs.Key.(*ast.Ident)
		val, _ = rs.Value.(*ast.Ident)
	}
	if rs == nil || key == nil || val == nil || rs.Tok != token.DEFINE || key.Name != "_" || val.Name == "_" {
		w.unfit(head.start, "E0318", "%s can't be compiled for a host build: a stream's loop is for _, m := range %s.Rows(), its index blank and its row named", text, name).
			Help = "for _, m := range " + name + ".Rows() { … }"
		return "", false
	}
	return val.Name, w.bindable(head.start, val.Name)
}

// streamRow is a stream's row, the one element its loop renders, and the
// path of its key in the row; nil, reported, when the row is other markup
// or has no key (E0355).
func (w *irWriter) streamRow(loop *jsxBlock, name, as string) (*jsxElem, hostir.Path) {
	head := loop.heads[0]
	var row *jsxElem
	for _, k := range flatten(loop.bodies[0]) {
		if t, ok := k.(*jsxText); ok && strings.TrimSpace(t.val) == "" {
			continue
		}
		if el, ok := k.(*jsxElem); ok && row == nil && el.comp == nil && !el.frag {
			row = el
			continue
		}
		row = nil
		break
	}
	if row == nil {
		w.errs.add("E0355", w.f.at(head.start), "a row of %s isn't one element", name).
			Help = "render each row as one element keyed by the record: <li key={m.id}>…</li>"
		return nil, nil
	}
	ka := attrNamed(row, "key")
	if ka == nil || ka.pass {
		w.errs.add("E0355", w.f.at(row.start), "a row of %s has no key", name).
			Help = "key the row's element by its record: <" + row.tag + " key={" + as + ".id}>"
		return nil, nil
	}
	key := w.itemKey([]jsxNode{row}, as)
	if key == nil {
		return nil, nil
	}
	if len(key) == 0 {
		w.errs.add("E0355", w.f.at(ka.off), "a row of %s can't be keyed by the whole row: a stream row's key is the field the stream is keyed by", name).
			Help = "key the row's element by the stream's key field: <" + row.tag + " key={" + as + ".id}>"
		return nil, nil
	}
	if w.rowKeys == nil {
		w.rowKeys = map[*jsxAttr]hostir.Path{}
	}
	w.rowKeys[ka] = append(hostir.Path{as}, key...)
	return row, key
}
