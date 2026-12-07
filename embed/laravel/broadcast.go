package vukalaravel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"

	"github.com/vuka-lang/vuka/embed/v2"
	"go.laravel.com/broadcast"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// broadcasts connects the pages' topics to the app's broadcasting. A topic
// is a channel's name on the wire, as Echo's: `orders.7` is public,
// `private-orders.7` is authorised by the app's own channel callbacks
// (Routes.Channels) for the visitor whose page asks. Events the app
// broadcasts to a channel reach the pages subscribed to it, through the
// same Reverb server the app's browsers listen on, so every replica
// receives them and a broadcast updates Echo tabs and vuka pages alike.
type broadcasts struct {
	connection string // the broadcast connection's name
	settings   config.BroadcastConnection
	appURL     string
	publish    func(ctx context.Context, topic string, data any) error
	logf       func(format string, args ...any)

	mu       sync.Mutex
	channels *routing.Channels // the app's, captured as the package registers its own
	client   *reverbClient
	sessions map[string]map[string]bool // page session → its topics
	counts   map[string]int             // topic → pages following it
	stopped  bool
}

// capture keeps the app's channel callbacks, which the framework hands to
// every package's registration before it adds the app's own: by the time a
// page asks, they are all there.
func (b *broadcasts) capture(channels *routing.Channels) {
	b.mu.Lock()
	b.channels = channels
	b.mu.Unlock()
}

// Subscribe implements embed.Subscriber.
func (b *broadcasts) Subscribe(ctx context.Context, session, topic string) error {
	b.mu.Lock()
	held := b.sessions[session][topic]
	b.mu.Unlock()
	if held {
		return nil
	}
	var channel broadcast.Channel
	if err := channel.UnmarshalText([]byte(topic)); err != nil {
		return fmt.Errorf("%q isn't a broadcast channel: %w", topic, err)
	}
	remote := b.settings.Driver == "reverb" && b.settings.Key != ""
	switch channel.Kind() {
	case broadcast.PresenceChannel:
		return fmt.Errorf("presence channels aren't supported by pages: %s", topic)
	case broadcast.PrivateChannel:
		if !remote {
			return fmt.Errorf("%s needs the Reverb broadcast connection (BROADCAST_CONNECTION=reverb): the connection %q can't authorise subscriptions", topic, b.connection)
		}
		if err := b.authorise(ctx, topic); err != nil {
			return err
		}
	}
	client, err := b.follow(remote)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return fmt.Errorf("the app is stopping")
	}
	if b.sessions == nil {
		b.sessions, b.counts = map[string]map[string]bool{}, map[string]int{}
	}
	if b.sessions[session] == nil {
		b.sessions[session] = map[string]bool{}
	}
	b.sessions[session][topic] = true
	b.counts[topic]++
	if b.counts[topic] == 1 && client != nil {
		client.subscribe(topic)
	}
	return nil
}

// Unsubscribe implements embed.Subscriber.
func (b *broadcasts) Unsubscribe(session, topic string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.sessions[session][topic] {
		return
	}
	delete(b.sessions[session], topic)
	if len(b.sessions[session]) == 0 {
		delete(b.sessions, session)
	}
	if b.counts[topic]--; b.counts[topic] <= 0 {
		delete(b.counts, topic)
		if b.client != nil {
			b.client.unsubscribe(topic)
		}
	}
}

// follow returns the Reverb client, started on the first page that needs
// it; nil when the connection isn't a Reverb one (a public channel then
// only hears what the program publishes itself).
func (b *broadcasts) follow(remote bool) (*reverbClient, error) {
	if !remote {
		return nil, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.client == nil {
		c, err := newReverbClient(b.settings.URL, b.settings.Key, b.settings.Secret, b.appURL, b.deliver, b.logf)
		if err != nil {
			return nil, err
		}
		b.client = c
		c.start()
	}
	return b.client, nil
}

// deliver hands a broadcast to the pages following its channel.
func (b *broadcasts) deliver(channel, event string, data json.RawMessage) {
	if err := b.publish(context.Background(), channel, embed.Event(event, data)); err != nil {
		b.logf("vukalaravel: delivering %s on %s: %v", event, channel, err)
	}
}

// stop ends the connection to Reverb and refuses new subscriptions.
func (b *broadcasts) stop() {
	b.mu.Lock()
	b.stopped = true
	c := b.client
	b.mu.Unlock()
	if c != nil {
		c.stop()
	}
}

// authorise asks the app's channel callbacks whether the visitor of ctx may
// listen on the private channel, as it would when Echo asks at
// POST /broadcasting/auth: the same request, with the visitor's
// authentication carried by ctx.
func (b *broadcasts) authorise(ctx context.Context, topic string) error {
	b.mu.Lock()
	channels := b.channels
	b.mu.Unlock()
	if channels == nil {
		return fmt.Errorf("the app has no broadcast channels to authorise %s", topic)
	}
	body, _ := json.Marshal(map[string]string{"socket_id": "1.1", "channel_name": topic})
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/broadcasting/auth", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	// the kernel wraps the request in state of its own and an application
	// scope of its own, so the request answered is the one carrying the
	// page's context: its application and its visitor's authentication
	r := web.NewRequest(req).WithContext(ctx)
	rec := httptest.NewRecorder()
	kernel := &web.Kernel{Config: config.From(ctx), Handler: func(*web.Request) *web.Response { return channels.Authorize(r) }}
	kernel.ServeHTTP(rec, req)
	switch rec.Code {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return fmt.Errorf("the visitor may not listen on %s", topic)
	}
	return fmt.Errorf("authorising %s answered %d", topic, rec.Code)
}

var _ embed.Subscriber = (*broadcasts)(nil)
