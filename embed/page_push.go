package vuka

import (
	"context"
	"encoding/json"

	"github.com/vuka-lang/ui/v2/live/host"
)

// pushState is what a call records to move the visitor or the page.
type pushState struct {
	navigate string
	patch    string
	events   []pushedEvent
}

type pushedEvent struct {
	Name   string
	Detail any
}

// PushNavigate moves the visitor to another page once the call's reply
// is applied.
func (p *Component) PushNavigate(url string) {
	if p.cc != nil {
		p.cc.navigate = url
	}
}

// PushPatch moves the page to another URL of its own route: its URL
// fields bind again and Update (or Mount) runs.
func (p *Component) PushPatch(url string) {
	if p.cc != nil {
		p.cc.patch = url
	}
}

// PushEvent fires an event on the page's root once the reply is applied,
// for the page's scripts: a CustomEvent of the name, its detail detail.
func (p *Component) PushEvent(name string, detail any) {
	if p.cc != nil {
		p.cc.events = append(p.cc.events, pushedEvent{name, detail})
	}
}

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

func init() {
	onStateResult(func(_ context.Context, _ *bridge, _ *pageSchema, cc *callState, res *host.StateResult) error {
		if cc.navigate != "" {
			res.Navigate = &host.Move{URL: cc.navigate}
		}
		if cc.patch != "" {
			res.Patch = &host.Move{URL: cc.patch}
		}
		for _, e := range cc.events {
			res.Events = append(res.Events, host.PushedEvent{Name: e.Name, Detail: e.Detail})
		}
		return nil
	})
}
