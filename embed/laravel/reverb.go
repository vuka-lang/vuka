package vukalaravel

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// reverbClient is the app's own subscriber to a Reverb server (the Pusher
// protocol): one WebSocket that follows the channels the pages ask for,
// signs its own subscriptions with the application's secret, and hands each
// event it receives to deliver. It reconnects with a backoff and subscribes
// again; the channels were authorised by the app's callbacks before they
// reached it.
type reverbClient struct {
	url    string // ws[s]://host:port/app/<key>?…
	key    string
	secret string
	origin string
	// deliver gets each event of a subscribed channel: its name and its
	// data, JSON.
	deliver func(channel, event string, data json.RawMessage)
	logf    func(format string, args ...any)

	mu       sync.Mutex
	channels map[string]bool
	conn     *websocket.Conn // nil while not connected
	socket   string          // the connection's id, while connected

	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

// newReverbClient builds the client for a Reverb server at base (the
// connection's http[s] URL) and the application's key and secret.
func newReverbClient(base, key, secret, origin string, deliver func(channel, event string, data json.RawMessage), logf func(string, ...any)) (*reverbClient, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("vukalaravel: the Reverb URL %q isn't a URL", base)
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	default:
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/app/" + url.PathEscape(key)
	u.RawQuery = url.Values{"protocol": {"7"}, "client": {"vuka"}, "version": {"1"}, "flash": {"false"}}.Encode()
	return &reverbClient{
		url: u.String(), key: key, secret: secret, origin: origin,
		deliver: deliver, logf: logf,
		channels: map[string]bool{}, done: make(chan struct{}),
	}, nil
}

// start runs the connection until stop; calling it again does nothing.
func (c *reverbClient) start() {
	c.once.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		c.cancel = cancel
		go func() {
			defer close(c.done)
			c.run(ctx)
		}()
	})
}

// stop ends the connection and waits for the loop.
func (c *reverbClient) stop() {
	c.mu.Lock()
	started := c.cancel != nil
	c.mu.Unlock()
	if !started {
		return
	}
	c.cancel()
	<-c.done
}

// subscribe follows a channel: now when connected, else when the
// connection comes up.
func (c *reverbClient) subscribe(channel string) {
	c.mu.Lock()
	c.channels[channel] = true
	conn, socket := c.conn, c.socket
	c.mu.Unlock()
	if conn != nil {
		c.send(conn, "pusher:subscribe", c.subscription(channel, socket))
	}
}

// unsubscribe stops following a channel.
func (c *reverbClient) unsubscribe(channel string) {
	c.mu.Lock()
	delete(c.channels, channel)
	conn := c.conn
	c.mu.Unlock()
	if conn != nil {
		c.send(conn, "pusher:unsubscribe", map[string]any{"channel": channel})
	}
}

// subscription is a subscribe event's data: private channels carry the
// signature of this connection's socket id and the channel.
func (c *reverbClient) subscription(channel, socket string) map[string]any {
	data := map[string]any{"channel": channel}
	if strings.HasPrefix(channel, "private-") {
		data["auth"] = c.key + ":" + sign(c.secret, socket+":"+channel)
	}
	return data
}

// sign is the hex HMAC-SHA256 of message under secret, as the Pusher
// protocol signs a subscription.
func sign(secret, message string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *reverbClient) send(conn *websocket.Conn, event string, data any) {
	b, err := json.Marshal(map[string]any{"event": event, "data": data})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
		conn.CloseNow() // the read loop sees it and reconnects
	}
}

const (
	reconnectMin = time.Second
	reconnectMax = 30 * time.Second
)

// run connects, reads until the connection ends, and connects again.
func (c *reverbClient) run(ctx context.Context) {
	backoff := reconnectMin
	for ctx.Err() == nil {
		connected, err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if connected {
			backoff = reconnectMin
		}
		c.logf("vukalaravel: the Reverb connection ended: %v; connecting again in %s", err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff/2 + rand.N(backoff/2+1)):
		}
		backoff = min(backoff*2, reconnectMax)
	}
}

// session is one connection: it subscribes to the wanted channels once the
// server says it is established, and reads until the connection ends.
func (c *reverbClient) session(ctx context.Context) (connected bool, err error) {
	header := http.Header{}
	if c.origin != "" {
		header.Set("Origin", c.origin)
	}
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dialCtx, c.url, &websocket.DialOptions{HTTPHeader: header})
	cancel()
	if err != nil {
		return false, err
	}
	conn.SetReadLimit(1 << 20)
	defer conn.CloseNow()
	defer func() {
		c.mu.Lock()
		c.conn, c.socket = nil, ""
		c.mu.Unlock()
	}()
	stop := context.AfterFunc(ctx, func() { conn.Close(websocket.StatusNormalClosure, "") })
	defer stop()

	var frame struct {
		Event   string          `json:"event"`
		Channel string          `json:"channel"`
		Data    json.RawMessage `json:"data"`
	}
	for {
		_, b, err := conn.Read(ctx)
		if err != nil {
			return connected, err
		}
		frame.Event, frame.Channel, frame.Data = "", "", nil
		if json.Unmarshal(b, &frame) != nil {
			continue
		}
		switch frame.Event {
		case "pusher:connection_established":
			var est struct {
				Socket string `json:"socket_id"`
			}
			if err := json.Unmarshal(unquote(frame.Data), &est); err != nil || est.Socket == "" {
				return connected, errors.New("the server's connection_established has no socket_id")
			}
			connected = true
			c.mu.Lock()
			c.conn, c.socket = conn, est.Socket
			wanted := make([]string, 0, len(c.channels))
			for ch := range c.channels {
				wanted = append(wanted, ch)
			}
			c.mu.Unlock()
			for _, ch := range wanted {
				c.send(conn, "pusher:subscribe", c.subscription(ch, est.Socket))
			}
		case "pusher:ping":
			c.send(conn, "pusher:pong", map[string]any{})
		case "pusher:error":
			c.logf("vukalaravel: Reverb: %s", unquote(frame.Data))
		case "pusher:subscription_error":
			c.logf("vukalaravel: Reverb refused the subscription to %s: %s", frame.Channel, unquote(frame.Data))
		case "pusher_internal:subscription_succeeded", "pusher:pong":
		default:
			if frame.Channel != "" && !strings.HasPrefix(frame.Event, "pusher") {
				c.mu.Lock()
				following := c.channels[frame.Channel]
				c.mu.Unlock()
				if following {
					c.deliver(frame.Channel, frame.Event, unquote(frame.Data))
				}
			}
		}
	}
}

// unquote is a frame's data as JSON: Pusher sends it as a string holding
// the JSON.
func unquote(data json.RawMessage) json.RawMessage {
	var s string
	if json.Unmarshal(data, &s) == nil {
		return json.RawMessage(s)
	}
	return data
}
