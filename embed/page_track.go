package vuka

import (
	"context"
	"slices"

	"github.com/vuka-lang/ui/v2/live/host"
)

// trackState is what a call records about the page's subscriptions, its
// presence on topics and the template variables it refreshes.
type trackState struct {
	subscribe []string
	hasSubs   bool
	track     []host.Track
	untrack   []string
	refresh   []string
}

// Subscribe replaces the topics the page listens on: a broadcast on one
// reaches its Info. Call it in Mount for the page's topics; calling it
// again (in any event) changes them, and Subscribe() with none ends
// them.
func (p *Component) Subscribe(topics ...string) {
	if p.cc != nil {
		p.cc.subscribe = topics
		p.cc.hasSubs = true
	}
}

// subscribed puts the topics a call subscribed to in its result: the
// session's topics once a call has named them, none when it named none.
func subscribed(cc *callState) []string {
	if !cc.hasSubs {
		return nil
	}
	if cc.subscribe == nil {
		return []string{}
	}
	return cc.subscribe
}

// Track makes the page a member of topic under key, with meta (any value
// with a JSON form): what a vuka.Presence field of the topic lists, on
// every page showing it. One membership per page and topic: tracking
// again replaces it. It ends when the page closes, or with Untrack.
func (p *Component) Track(topic, key string, meta any) {
	if p.cc == nil {
		return
	}
	p.cc.untrack = slices.DeleteFunc(p.cc.untrack, func(t string) bool { return t == topic })
	p.cc.track = slices.DeleteFunc(p.cc.track, func(t host.Track) bool { return t.Topic == topic })
	p.cc.track = append(p.cc.track, host.Track{Topic: topic, Key: key, Meta: jsonValue(meta)})
}

// Untrack ends the page's membership of topic.
func (p *Component) Untrack(topic string) {
	if p.cc == nil {
		return
	}
	p.cc.track = slices.DeleteFunc(p.cc.track, func(t host.Track) bool { return t.Topic == topic })
	if !slices.Contains(p.cc.untrack, topic) {
		p.cc.untrack = append(p.cc.untrack, topic)
	}
}

// RefreshContext has the functions of the template variables names
// (vuka.Context, vuka.Shared's "shared") run again on their next read, as
// full vuka's web.RefreshVars: an event that changed what one computes
// (the user renamed themselves) calls it, and the render after the call
// shows the new values. Without it a live page keeps a variable's value
// across its events.
func (p *Component) RefreshContext(names ...string) {
	if p.cc == nil {
		return
	}
	for _, n := range names {
		if !slices.Contains(p.cc.refresh, n) {
			p.cc.refresh = append(p.cc.refresh, n)
		}
	}
}

func init() {
	onStateResult(func(_ context.Context, _ *bridge, _ *pageSchema, cc *callState, res *host.StateResult) error {
		res.Subscribe = subscribed(cc)
		res.Track, res.Untrack, res.Refresh = cc.track, cc.untrack, cc.refresh
		return nil
	})
	onMountResult(func(_ context.Context, _ *bridge, _ *pageSchema, cc *callState, res *host.MountResult) error {
		res.Subscribe = subscribed(cc)
		res.Track, res.Untrack = cc.track, cc.untrack
		return nil
	})
}
