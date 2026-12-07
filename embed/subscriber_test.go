package embed

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2/live/host"
)

// Feed is a page on topics its Mount and events choose.
type Feed struct {
	Page
	Room string
	Last string
	Got  []string
}

func (f *Feed) Mount(ctx context.Context) error {
	f.Subscribe("private-rooms." + f.Room)
	return nil
}

func (f *Feed) Move(ctx context.Context, room string) error {
	f.Room = room
	f.Subscribe("private-rooms." + room)
	return nil
}

func (f *Feed) Close(ctx context.Context) error {
	f.Subscribe()
	return nil
}

func (f *Feed) Info(ctx context.Context, m Message) error {
	var v struct{ Body string }
	if len(m.Data) > 0 {
		m.Decode(&v)
	}
	f.Last = m.Event + ":" + v.Body
	f.Got = append(f.Got, m.Topic)
	return nil
}

var feedFS = fstest.MapFS{"feed.vuka.html": {Data: []byte(`<main><p>{Last}</p></main>`)}}

// subscriber records what the pages ask for and refuses a topic.
type subscriber struct {
	mu     sync.Mutex
	refuse string
	live   map[string][]string // session → topics
}

func (s *subscriber) Subscribe(ctx context.Context, session, topic string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if topic == s.refuse {
		return errors.New("no")
	}
	if s.live == nil {
		s.live = map[string][]string{}
	}
	if !slices.Contains(s.live[session], topic) {
		s.live[session] = append(s.live[session], topic)
	}
	return nil
}

func (s *subscriber) Unsubscribe(session, topic string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live[session] = slices.DeleteFunc(s.live[session], func(t string) bool { return t == topic })
	if len(s.live[session]) == 0 {
		delete(s.live, session)
	}
}

func (s *subscriber) topics(session string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.live[session])
}

func feedBridge(t *testing.T, sub *subscriber) *bridge {
	t.Helper()
	app, err := New(Pages(feedFS), Subscriptions(sub))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&Feed{Room: "1"})
	b, err := app.ready(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return b.br
}

func TestSubscriberFollowsAPagesTopics(t *testing.T) {
	sub := &subscriber{}
	br := feedBridge(t, sub)
	ctx := context.Background()

	res, err := br.Mount(ctx, host.MountRequest{Component: "Feed", Session: "s1", State: map[string]any{"Room": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"private-rooms.1"}; !slices.Equal(res.Subscribe, want) || !slices.Equal(sub.topics("s1"), want) {
		t.Fatalf("mount: result %v, subscribed %v; want %v", res.Subscribe, sub.topics("s1"), want)
	}

	// changing topics asks for the new one and lets the old one go
	if _, err := br.Event(ctx, host.EventRequest{Component: "Feed", Session: "s1", Event: "Move", State: map[string]any{"Room": "1"}, Args: []any{"2"}}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"private-rooms.2"}; !slices.Equal(sub.topics("s1"), want) {
		t.Fatalf("after Move: subscribed %v, want %v", sub.topics("s1"), want)
	}

	// a refused topic fails the call and leaves the subscriptions as they were
	sub.refuse = "private-rooms.9"
	_, err = br.Event(ctx, host.EventRequest{Component: "Feed", Session: "s1", Event: "Move", State: map[string]any{"Room": "2"}, Args: []any{"9"}})
	var he *host.Error
	if !errors.As(err, &he) || he.Code != "forbidden" {
		t.Fatalf("refused move: %v, want a forbidden error", err)
	}
	if want := []string{"private-rooms.2"}; !slices.Equal(sub.topics("s1"), want) {
		t.Fatalf("after the refusal: subscribed %v, want %v", sub.topics("s1"), want)
	}

	// no topics: the page's subscriptions end
	if _, err := br.Event(ctx, host.EventRequest{Component: "Feed", Session: "s1", Event: "Close", State: map[string]any{"Room": "2"}}); err != nil {
		t.Fatal(err)
	}
	if got := sub.topics("s1"); len(got) != 0 {
		t.Fatalf("after Close: subscribed %v", got)
	}
}

func TestSubscriberLetsGoWhenThePageUnmounts(t *testing.T) {
	sub := &subscriber{}
	br := feedBridge(t, sub)
	ctx := context.Background()
	for _, session := range []string{"a", "b"} {
		if _, err := br.Mount(ctx, host.MountRequest{Component: "Feed", Session: session, State: map[string]any{"Room": "1"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := br.Unmount(ctx, host.UnmountRequest{Component: "Feed", Session: "a"}); err != nil {
		t.Fatal(err)
	}
	if len(sub.topics("a")) != 0 || len(sub.topics("b")) != 1 {
		t.Fatalf("after a unmounted: a %v, b %v", sub.topics("a"), sub.topics("b"))
	}
}

// A broadcast that names its event reaches Info with it.
func TestInfoGetsTheEventsName(t *testing.T) {
	br := feedBridge(t, &subscriber{})
	res, err := br.Info(context.Background(), host.InfoRequest{
		Component: "Feed", Session: "s", Topic: "private-rooms.1", State: map[string]any{"Room": "1"},
		Data: Event("MessageSent", map[string]any{"Body": "hi"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.State["Last"]; got != "MessageSent:hi" {
		t.Fatalf("Last %v, want MessageSent:hi", got)
	}
	res, err = br.Info(context.Background(), host.InfoRequest{Component: "Feed", Session: "s", Topic: "t", State: map[string]any{}, Data: map[string]any{"Body": "plain"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.State["Last"]; got != ":plain" {
		t.Fatalf("Last %v, want :plain", got)
	}
}
