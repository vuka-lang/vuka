package vuka

import (
	"context"

	"github.com/vuka-lang/ui/v2/live/host"
)

// trackState is what a call records about the page's subscriptions.
type trackState struct {
	subscribe []string
	hasSubs   bool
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

func init() {
	onStateResult(func(_ context.Context, _ *bridge, _ *pageSchema, cc *callState, res *host.StateResult) error {
		res.Subscribe = subscribed(cc)
		return nil
	})
	onMountResult(func(_ context.Context, _ *bridge, _ *pageSchema, cc *callState, res *host.MountResult) error {
		res.Subscribe = subscribed(cc)
		return nil
	})
}
