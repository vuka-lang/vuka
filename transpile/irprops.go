package transpile

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Props of a host build's components (docs/ui/components.md): what a tag
// that leaves a prop out gives it, and what a tag may write for it.
//
//	Tone Tone `vuka:"default=neutral"`   a default, read as the prop's type
//	Note Option[string]                   a plain value given is Some; left out, None
//	ID   AutoID                           an id named by the tag's place
//
// and a quoted value on a prop of a defined type is one of the constants its
// package declares (E0196), unless the type is open.

// HostEnum is the constants of a defined type a prop is: its name as a
// message says it, and each constant by name and value (a string, or a
// whole number as float64). Open: the type takes other values too.
type HostEnum struct {
	Type   string
	Values []HostEnumValue
	Open   bool
}

// HostEnumValue is one constant of an enum.
type HostEnumValue struct {
	Name  string
	Value any
}

// omittedArg is what a tag that leaves the prop p out passes: its
// default, an id for an AutoID, none for an Option, else the type's zero
// value. A live component's props left out stay unset (live).
func (w *irWriter) omittedArg(c *irCall, p HostParam, live bool) hostir.Operand {
	switch {
	case p.HasDefault:
		return hostir.Literal(p.Default)
	case p.AutoID:
		site := hostir.Literal(fmt.Sprintf("%s:%d", w.f.name, c.off))
		return hostir.Expression(hostir.Operation("autoid", hostir.Expr{Lit: site.Lit}))
	case p.Optional:
		return hostir.Literal(nil)
	}
	return zeroArg(p.Type)
}

// checkEnum reports a quoted value, or a whole number, set on a prop of a
// defined type that declares no constant of that value: E0196.
func (w *irWriter) checkEnum(c *irCall, a *jsxAttr, p HostParam, op hostir.Operand) {
	en := p.Enum
	if en == nil || en.Open || len(en.Values) == 0 || a.omit || a.stmts || a.pass {
		return
	}
	var lit any
	var text, written string
	switch {
	case a.kind == 's':
		lit, text = a.val, strconv.Quote(a.val)
		written = text
	case a.kind == 'e' && op.P == nil && op.X == nil:
		var n json.Number
		if json.Unmarshal(op.Lit, &n) != nil {
			return
		}
		f, err := n.Float64()
		if err != nil || f != float64(int64(f)) {
			return
		}
		lit, text = f, n.String()
		written = "{" + text + "}"
	default:
		return
	}
	for _, v := range en.Values {
		if fmt.Sprint(v.Value) == fmt.Sprint(lit) {
			return
		}
	}
	e := w.errs.add("E0196", w.f.at(a.off), "<%s %s=%s>: %s is no %s", c.tag, a.name, written, text, en.Type)
	var shown, vals []string
	for _, v := range en.Values {
		if s, ok := v.Value.(string); ok {
			shown = append(shown, strconv.Quote(s))
			vals = append(vals, s)
		} else {
			shown = append(shown, fmt.Sprint(v.Value))
		}
	}
	if s, ok := lit.(string); ok {
		for _, v := range en.Values {
			if strings.EqualFold(s, v.Name) {
				e.Suggest = strconv.Quote(fmt.Sprint(v.Value))
			}
		}
		if e.Suggest == "" {
			if near := closestName(s, vals); near != "" {
				e.Suggest = strconv.Quote(near)
			}
		}
	}
	list := shown
	if len(list) > 8 {
		list = append(list[:8:8], "…")
	}
	e.Help = fmt.Sprintf("%s takes the value of one of its constants: %s, or {%s(x)} for any other", en.Type, strings.Join(list, ", "), en.Type)
}

// isAutoID reports whether the expression names an AutoID param of the
// component being compiled.
func (w *irWriter) isAutoID(name string) bool {
	p, ok := w.typed[name]
	return ok && p.AutoID
}

// suffixCall is the AutoID param p of ID.Suffix(part), nil for another
// call.
func (w *irWriter) suffixCall(c *ast.CallExpr) *ast.Ident {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Suffix" {
		return nil
	}
	if id, ok := sel.X.(*ast.Ident); ok && w.isAutoID(id.Name) {
		return id
	}
	return nil
}
