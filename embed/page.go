package vuka

import "github.com/vuka-lang/ui/v2/live/host"

// Component is what a page's struct embeds, and a component's: the markup's
// location decides which it is (a page file at the top of the pages tree, a
// file under components/). Page is the name it had. Its methods act on the call
// being served (an event, Mount, Update, Info) and record what the
// call's result carries: flashes, navigations, subscriptions. Outside a
// call they are no-ops.
type Component struct {
	cc *callState
}

// Page is Component, under the name pages gave it.
type Page = Component

// callState is one call's recordings, drained into its result. What the
// workstreams record lives in their own files' structs, embedded here.
type callState struct {
	session string
	user    *User
	flash   []flashMsg
	signIn  string
	signOut bool
	pushState
	trackState
	signalState
	uploadState
}

type flashMsg struct {
	Level string
	Text  string
}

// ID names the page instance being served: stable for its life, "" when
// no call runs.
func (p *Component) ID() string {
	if p.cc == nil {
		return ""
	}
	return p.cc.session
}

// User is the signed-in visitor, nil for an anonymous one. It is what
// the markup's ctx.user shows.
func (p *Component) User() *User {
	if p.cc == nil {
		return nil
	}
	return p.cc.user
}

// Flash leaves a message for the visitor: level is the app's own word
// ("info", "success", "warning", "error").
func (p *Component) Flash(level, text string) {
	if p.cc != nil {
		p.cc.flash = append(p.cc.flash, flashMsg{level, text})
	}
}

// SignIn signs the visitor's session in as the user with the given id —
// one the app's Users loader (or Identity bridge) can resolve. It lands
// with the call's result; a sign-in needs an HTTP response, so it works
// from Mount and from events of a page just loading, not over a
// long-lived socket.
func (p *Component) SignIn(id string) {
	if p.cc != nil {
		p.cc.signIn = id
	}
}

// SignOut ends the visitor's signed-in session.
func (p *Component) SignOut() {
	if p.cc != nil {
		p.cc.signOut = true
	}
}

// pageHooks is the embedded Page as the host bridge reaches it.
func (p *Component) hooks() *Component { return p }

type pageEmbedded interface{ hooks() *Component }

// uploadState is the files an event was given, by upload field.
type uploadState struct {
	uploads map[string][]host.UploadEntry
}
