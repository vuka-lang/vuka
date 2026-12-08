package transpile

// Host-template features register their handling here instead of editing
// element() and attrs() in ir.go: each feature adds its hooks from an init
// in its own ir<name>.go file, so two features never share a switch.

// irElementHook takes an element before the writer's own handling. It
// returns true when it wrote the element (or reported why it can't be),
// which ends the element's handling.
type irElementHook func(w *irWriter, b *irBuilder, el *jsxElem) bool

// irAttrHook takes an attribute of an element before the writer's own
// handling, in the order the element wrote them. It returns true when it
// wrote the attribute (or reported why it can't be). An event attribute,
// its modifiers included, reaches a hook before the event writer does.
type irAttrHook func(w *irWriter, b *irBuilder, el *jsxElem, a *jsxAttr) bool

var (
	irElementHooks []irElementHook
	irAttrHooks    []irAttrHook
)

func onElement(h irElementHook) { irElementHooks = append(irElementHooks, h) }
func onAttr(h irAttrHook)       { irAttrHooks = append(irAttrHooks, h) }

func (w *irWriter) hookedElement(b *irBuilder, el *jsxElem) bool {
	for _, h := range irElementHooks {
		if h(w, b, el) {
			return true
		}
	}
	return false
}

func (w *irWriter) hookedAttr(b *irBuilder, el *jsxElem, a *jsxAttr) bool {
	for _, h := range irAttrHooks {
		if h(w, b, el, a) {
			return true
		}
	}
	return false
}
