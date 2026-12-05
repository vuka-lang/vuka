package embed

import (
	"encoding/json"
)

// Page is what a live page's struct embeds. Its methods act on the call
// being served (an event, Mount, Update, Info) and record what the
// call's result carries: flashes, navigations, subscriptions. Outside a
// call they are no-ops.
type Page struct {
	cc *callState
}

// callState is one call's recordings, drained into its result.
type callState struct {
	session   string
	user      *User
	flash     []flashMsg
	subscribe []string
	hasSubs   bool
	navigate  string
	patch     string
	events    []pushedEvent
	signIn    string
	signOut   bool
}

type flashMsg struct {
	Level string
	Text  string
}

type pushedEvent struct {
	Name   string
	Detail any
}

// ID names the page instance being served: stable for its life, "" when
// no call runs.
func (p *Page) ID() string {
	if p.cc == nil {
		return ""
	}
	return p.cc.session
}

// User is the signed-in visitor, nil for an anonymous one. It is what
// the markup's ctx.user shows.
func (p *Page) User() *User {
	if p.cc == nil {
		return nil
	}
	return p.cc.user
}

// Flash leaves a message for the visitor: level is the app's own word
// ("info", "success", "warning", "error").
func (p *Page) Flash(level, text string) {
	if p.cc != nil {
		p.cc.flash = append(p.cc.flash, flashMsg{level, text})
	}
}

// Subscribe replaces the topics the page listens on: a broadcast on one
// reaches its Info. Call it in Mount for the page's topics; calling it
// again (in any event) changes them, and Subscribe() with none ends
// them.
func (p *Page) Subscribe(topics ...string) {
	if p.cc != nil {
		p.cc.subscribe = topics
		p.cc.hasSubs = true
	}
}

// PushNavigate moves the visitor to another page once the call's reply
// is applied.
func (p *Page) PushNavigate(url string) {
	if p.cc != nil {
		p.cc.navigate = url
	}
}

// PushPatch moves the page to another URL of its own route: its URL
// fields bind again and Update (or Mount) runs.
func (p *Page) PushPatch(url string) {
	if p.cc != nil {
		p.cc.patch = url
	}
}

// PushEvent fires an event on the page's root once the reply is applied,
// for the page's scripts: a CustomEvent of the name, its detail detail.
func (p *Page) PushEvent(name string, detail any) {
	if p.cc != nil {
		p.cc.events = append(p.cc.events, pushedEvent{name, detail})
	}
}

// SignIn signs the visitor's session in as the user with the given id —
// one the app's Users loader (or Identity bridge) can resolve. It lands
// with the call's result; a sign-in needs an HTTP response, so it works
// from Mount and from events of a page just loading, not over a
// long-lived socket.
func (p *Page) SignIn(id string) {
	if p.cc != nil {
		p.cc.signIn = id
	}
}

// SignOut ends the visitor's signed-in session.
func (p *Page) SignOut() {
	if p.cc != nil {
		p.cc.signOut = true
	}
}

// pageHooks is the embedded Page as the host bridge reaches it.
func (p *Page) hooks() *Page { return p }

type pageEmbedded interface{ hooks() *Page }

// detail marshals a pushed event's detail.
func (e pushedEvent) detail() json.RawMessage {
	if e.Detail == nil {
		return nil
	}
	b, err := json.Marshal(e.Detail)
	if err != nil {
		return nil
	}
	return b
}
