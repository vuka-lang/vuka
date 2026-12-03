package hostir

// PageRoot is the first segment of a path reading the page's title and
// breadcrumbs, what ui.PageTitle(ctx) and ui.PageCrumbs(ctx) compile to:
// ["$page","title"], ["$page","crumbs"], each crumb an object with Label
// and Href, as ui.Crumb has them (docs/design/host-engine.md, "Titles and
// the document head").
const PageRoot = "$page"

// PageText is a title's or a breadcrumb's text, a template with holes ("Room
// {room}"): the concatenation of its parts, each a path or a literal. It
// encodes as its one part, {"lit":…} or {"p":[…]}, or as {"cat":[…]}.
type PageText struct {
	Parts []Operand
}

func (t PageText) MarshalJSON() ([]byte, error) {
	switch len(t.Parts) {
	case 0:
		return encode(Literal(""))
	case 1:
		return encode(t.Parts[0])
	}
	return encode(struct {
		Cat []Operand `json:"cat"`
	}{t.Parts})
}

// Document is what a host build's head compiles to: the markup every
// page's <head> holds, after the engine's <meta> tags and <title>, and the
// <html>'s lang — the manifest's "head" and "lang".
type Document struct {
	Head *Tree  `json:"head,omitempty"`
	Lang string `json:"lang,omitempty"`
}

// MarshalTexts is texts, a JSON list, indented by indent ("" compact).
func MarshalTexts(texts []PageText, indent string) ([]byte, error) {
	if texts == nil {
		texts = []PageText{}
	}
	return marshalIndent(texts, indent)
}

// MarshalDocument is d's JSON, indented by indent ("" compact).
func MarshalDocument(d *Document, indent string) ([]byte, error) {
	return marshalIndent(d, indent)
}
