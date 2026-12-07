// Package vukatest tests an app's vuka pages inside laraveltest, as a visitor
// uses them: the page is a request through the app's router, and every click
// or submit is a request through it too, so the app's middleware (session,
// CSRF, auth, throttling), policies and validation run in the test as they
// do in production. The patch an event causes comes down the page's event
// stream, as in a browser.
//
//	func TestCounter(t *testing.T) {
//		app := laraveltest.New(t, bootstrap.Options())
//		p := vukatest.Visit(t, app, "/counter", vukatest.As(user))
//		p.Click("+1")
//		p.AssertSee("1")
//		p.Submit("form", vukatest.Fields{"title": ""}).AssertError("title", "The title field is required.")
//	}
//
// The page must be mounted where POSTs reach it (a route pattern with no
// method), as events as requests need. No layout or CSS and no scripts: for
// those, a browser test.
package vukatest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vuka-lang/vuka/embed/laravel/v2/internal/tap"
	"go.laravel.com/laraveltest"
	"golang.org/x/net/html"
)

// Timeout is how long a reply or an assertion waits for the page.
var Timeout = 5 * time.Second

const (
	liveRoute = "/_vuka/live"
	bodyType  = "text/plain;charset=UTF-8"
)

// Fields are the values a Submit gives a form's controls, by name; the rest
// keep the values the page rendered them with.
type Fields map[string]string

// Option customises a Visit.
type Option func(*visit)

type visit struct {
	with []func(*laraveltest.Client) *laraveltest.Client
}

// As visits as the signed-in user, as laraveltest's ActingAs does.
func As[U any](user *U) Option {
	return func(v *visit) {
		v.with = append(v.with, func(c *laraveltest.Client) *laraveltest.Client { return c.ActingAs(user) })
	}
}

// WithHeader sends a header with every request of the page.
func WithHeader(key, value string) Option {
	return func(v *visit) {
		v.with = append(v.with, func(c *laraveltest.Client) *laraveltest.Client { return c.WithHeader(key, value) })
	}
}

// Page is a visited page.
type Page struct {
	t      testing.TB
	client *laraveltest.Client
	path   string

	mu      sync.Mutex
	status  int
	refused string // what the last refused request answered
	doc     *html.Node
	changed chan struct{}
	waits   map[int]chan message
	failure string // why the last event failed: a refusal, or its handler's error
	ref     int
	closed  string

	token, csrf string // the page's live token and the framework's CSRF token
	id          string // the event stream's connection
	key         string
	cancel      context.CancelFunc
}

type message struct {
	Type    string `json:"type"`
	Ref     int    `json:"ref"`
	HTML    string `json:"html"`
	Error   string `json:"error"`
	URL     string `json:"url"`
	Updates []struct {
		ID   string `json:"id"`
		HTML string `json:"html"`
	} `json:"updates"`
}

// Visit loads path through the app's router. A page that is live joins its
// event stream, so Click and Submit work; the page is closed when the test
// ends.
func Visit(t testing.TB, app *laraveltest.Client, path string, opts ...Option) *Page {
	t.Helper()
	var v visit
	for _, o := range opts {
		o(&v)
	}
	client := app
	for _, w := range v.with {
		client = w(client)
	}
	p := &Page{t: t, client: client, path: path, changed: make(chan struct{}), waits: map[int]chan message{}}
	t.Cleanup(p.close)
	p.load(path)
	return p
}

// load replaces the page with another path's.
func (p *Page) load(path string) {
	p.t.Helper()
	p.close()
	p.path = path
	res := p.client.Get(path)
	p.mu.Lock()
	p.status, p.refused, p.closed = res.Status, "", ""
	p.doc = parse(unwrapInertia(res.Body))
	p.mu.Unlock()
	if res.Status != 200 {
		p.t.Logf("vukatest: GET %s answered %d: %v", path, res.Status, res.Cause)
		return
	}
	p.token, p.csrf = attrOf(p.doc, "data-vk-token"), attrOf(p.doc, "data-vk-csrf")
	if p.token != "" {
		p.connect()
	}
}

// inertiaPage is the page object an Inertia document carries in its
// data-page script.
var inertiaPage = regexp.MustCompile(`(?s)<script data-page="[^"]*" type="application/json">(.*?)</script>`)

// unwrapInertia is the document of a vuka page given through the Inertia
// presenter: the script that starts its runtime sits in the page object's
// props, and the page's markup in the app element (a full load) or in the
// props (as the Vuka component puts it in the document in a browser). Any
// other body is returned as it is.
func unwrapInertia(body string) string {
	m := inertiaPage.FindStringSubmatch(body)
	if m == nil {
		return body
	}
	var page struct {
		Props struct {
			HTML    string `json:"html"`
			Token   string `json:"token"`
			Runtime struct {
				Src   string            `json:"src"`
				Attrs map[string]string `json:"attrs"`
			} `json:"runtime"`
		} `json:"props"`
	}
	if json.Unmarshal([]byte(m[1]), &page) != nil {
		return body
	}
	markup := page.Props.HTML
	if markup == "" {
		markup = painted(body)
	}
	if markup == "" {
		return body
	}
	var b strings.Builder
	b.WriteString("<html><body>" + markup)
	if rt := page.Props.Runtime; rt.Src != "" {
		b.WriteString(`<script src="` + html.EscapeString(rt.Src) + `"`)
		if page.Props.Token != "" {
			b.WriteString(` data-vk-token="` + html.EscapeString(page.Props.Token) + `"`)
		}
		for k, v := range rt.Attrs {
			b.WriteString(" " + k + `="` + html.EscapeString(v) + `"`)
		}
		b.WriteString("></script>")
	}
	b.WriteString("</body></html>")
	return b.String()
}

// painted is the markup the server put in the app element of a full load.
func painted(body string) string {
	var out string
	walk(parse(body), func(n *html.Node) bool {
		if attr(n, "data-vuka-page") == "" {
			return false
		}
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			html.Render(&b, c)
		}
		out = b.String()
		return true
	})
	return out
}

func (p *Page) close() {
	p.mu.Lock()
	cancel, key := p.cancel, p.key
	p.cancel, p.key, p.id = nil, "", ""
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if key != "" {
		tap.Close(key)
	}
}

// stoppable is a request's context, with the signed-in user and the rest
// of its values, that ends when the page's stream is closed.
type stoppable struct {
	context.Context
	stop context.Context
}

func (s stoppable) Done() <-chan struct{} { return s.stop.Done() }

func (s stoppable) Err() error { return s.stop.Err() }

// connect opens the page's event stream through the router and joins it.
func (p *Page) connect() {
	p.t.Helper()
	key := fmt.Sprintf("%p-%d", p, time.Now().UnixNano())
	stream := tap.New(key)
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.key, p.cancel = key, cancel
	p.mu.Unlock()

	client := p.client.WithHeader(tap.Header, key).WithHeader("Accept", "text/event-stream").
		WithContext(func(c context.Context) context.Context { return stoppable{Context: c, stop: ctx} })
	go client.Get(liveRoute + "?transport=sse&t=" + url.QueryEscape(p.token))

	ready := make(chan string, 1)
	go p.read(ctx, stream, ready)
	select {
	case id := <-ready:
		p.mu.Lock()
		p.id = id
		p.mu.Unlock()
	case <-time.After(Timeout):
		p.t.Fatalf("vukatest: %s: the event stream opened no connection", p.path)
	}
	reply, ok := p.post(liveRoute+"?c="+url.QueryEscape(p.id), map[string]any{"type": "join", "v": 1}, true)
	if !ok {
		p.t.Fatalf("vukatest: %s: joining the page answered %d %s", p.path, p.Status(), p.refusal())
	}
	if reply.Type == "error" {
		p.t.Fatalf("vukatest: %s: joining the page: %s", p.path, reply.Error)
	}
}

// read follows the stream: its first event names the connection, the rest
// are the page's replies and pushes.
func (p *Page) read(ctx context.Context, stream *tap.Tap, ready chan<- string) {
	var pending []byte
	var name string
	var data []string
	first := true
	for {
		chunk := stream.Take(ctx.Done())
		if chunk == nil {
			return
		}
		pending = append(pending, chunk...)
		for {
			i := bytes.IndexByte(pending, '\n')
			if i < 0 {
				break
			}
			line := strings.TrimRight(string(pending[:i]), "\r")
			pending = pending[i+1:]
			switch {
			case line == "":
				if data == nil {
					name = ""
					continue
				}
				payload := strings.Join(data, "\n")
				if first && name == "ready" {
					first = false
					var r struct{ ID string }
					json.Unmarshal([]byte(payload), &r)
					ready <- r.ID
				} else if name == "close" {
					p.mu.Lock()
					p.closed = payload
					p.mu.Unlock()
				} else if name == "" {
					p.apply(payload)
				}
				name, data = "", nil
			case strings.HasPrefix(line, ":"):
			case strings.HasPrefix(line, "event: "):
				name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				data = append(data, strings.TrimPrefix(line, "data: "))
			}
		}
	}
}

// apply takes one message of the stream: a render replaces the page, a patch
// replaces the components it names.
func (p *Page) apply(payload string) {
	var m message
	if json.Unmarshal([]byte(payload), &m) != nil {
		return
	}
	p.mu.Lock()
	switch m.Type {
	case "render":
		p.doc = replaceBody(p.doc, m.HTML)
	case "patch":
		for _, u := range m.Updates {
			replaceInstance(p.doc, u.ID, u.HTML)
		}
	}
	if m.Error != "" {
		p.failure = m.Error
	}
	ch := p.waits[m.Ref]
	delete(p.waits, m.Ref)
	old := p.changed
	p.changed = make(chan struct{})
	p.mu.Unlock()
	close(old)
	if ch != nil {
		ch <- m
	}
}

// post sends a message of the live protocol through the router: the join to
// the runtime's route, an event to the page's own route (where the app's
// middleware runs on it). It waits for the reply on the stream.
func (p *Page) post(to string, msg map[string]any, join bool) (message, bool) {
	p.t.Helper()
	p.mu.Lock()
	p.ref++
	ref := p.ref
	id := p.id
	reply := make(chan message, 1)
	p.waits[ref] = reply
	p.failure = ""
	p.mu.Unlock()
	msg["ref"] = ref
	body, _ := json.Marshal(msg)
	client := p.client.WithHeader("X-CSRF-TOKEN", p.csrf)
	if !join {
		client = client.WithHeader("Vk-Event", id).WithHeader("Accept", "application/json").WithHeader("X-Requested-With", "XMLHttpRequest")
	}
	res := client.PostBody(to, bodyType, body)
	p.mu.Lock()
	p.status = res.Status
	p.mu.Unlock()
	if res.Status != 204 {
		p.mu.Lock()
		delete(p.waits, ref)
		p.refused = strings.TrimSpace(res.Body)
		p.failure = p.refused
		p.mu.Unlock()
		return message{}, false
	}
	select {
	case m := <-reply:
		return m, true
	case <-time.After(Timeout):
		p.t.Fatalf("vukatest: %s: no reply to the %v within %s", p.path, msg["event"], Timeout)
	}
	return message{}, false
}

// event sends an event of the page and applies its reply.
func (p *Page) event(msg map[string]any) *Page {
	p.t.Helper()
	if p.id == "" {
		p.t.Fatalf("vukatest: %s isn't a live page (status %d), so it has no events", p.path, p.Status())
	}
	msg["type"] = "event"
	if m, ok := p.post(p.path, msg, false); ok && m.Type == "redirect" && m.URL != "" {
		p.load(m.URL)
	}
	return p
}

// Click clicks the button or link with this text (or label, or value).
func (p *Page) Click(label string) *Page {
	p.t.Helper()
	p.mu.Lock()
	el := findClickable(p.doc, label)
	p.mu.Unlock()
	if el == nil {
		p.t.Fatalf("vukatest: %s has no button or link %q; it shows:\n%s", p.path, label, p.Text())
	}
	if target := attr(el, "data-vk-on-click"); target != "" {
		return p.event(map[string]any{"target": target, "event": "click"})
	}
	if ops := attr(el, "data-vk-js-click"); ops != "" {
		h, args, err := pushOf(ops)
		if err != nil {
			p.t.Fatalf("vukatest: clicking %q: %v", label, err)
		}
		if h != "" {
			m := map[string]any{"target": h, "event": "click"}
			if args != nil {
				m["args"] = args
			}
			return p.event(m)
		}
	}
	if href := attr(el, "href"); href != "" {
		p.load(href)
		return p
	}
	p.t.Fatalf("vukatest: %q on %s does nothing when clicked", label, p.path)
	return p
}

// Submit submits the form (a selector: a tag, #id, .class, or tag#id.class),
// with the controls' rendered values under fields.
func (p *Page) Submit(selector string, fields Fields) *Page {
	p.t.Helper()
	p.mu.Lock()
	form := find(p.doc, selector)
	var values map[string][]string
	var target string
	if form != nil {
		values, target = formValues(form), attr(form, "data-vk-on-submit")
	}
	p.mu.Unlock()
	if form == nil {
		p.t.Fatalf("vukatest: %s has no form %q; it shows:\n%s", p.path, selector, p.Text())
	}
	if target == "" {
		p.t.Fatalf("vukatest: the form %q on %s has no live submit", selector, p.path)
	}
	for k, v := range fields {
		values[k] = []string{v}
	}
	return p.event(map[string]any{"target": target, "event": "submit", "form": values})
}

// Status is the status of the last request the page made: the page's own,
// then each event's (204 when it ran, else what the framework answered).
func (p *Page) Status() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// refusal is the body of the last refused request.
func (p *Page) refusal() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.refused
}

// Failure is why the last event failed: what the framework refused it with
// (a 419, a 403, a throttle) or the error its handler returned; "" when it
// ran.
func (p *Page) Failure() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failure
}

// AssertFailed waits until the last event has failed with a message that
// contains the text.
func (p *Page) AssertFailed(contains string) *Page {
	p.t.Helper()
	p.until(fmt.Sprintf("an event failure saying %q", contains), func() bool { return strings.Contains(p.failure, contains) })
	return p
}

// Text is what the page shows, as text.
func (p *Page) Text() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return text(p.doc)
}

// AssertStatus fails unless the last request answered status.
func (p *Page) AssertStatus(status int) *Page {
	p.t.Helper()
	if got := p.Status(); got != status {
		p.t.Fatalf("vukatest: %s: the last request answered %d, want %d\n%s", p.path, got, status, p.refusal())
	}
	return p
}

// AssertSee waits until the page shows the text.
func (p *Page) AssertSee(want string) *Page {
	p.t.Helper()
	p.until(fmt.Sprintf("see %q", want), func() bool { return strings.Contains(text(p.doc), squash(want)) })
	return p
}

// AssertDontSee fails if the page shows the text now.
func (p *Page) AssertDontSee(unwanted string) *Page {
	p.t.Helper()
	if got := p.Text(); strings.Contains(got, squash(unwanted)) {
		p.t.Fatalf("vukatest: %s shows %q:\n%s", p.path, unwanted, got)
	}
	return p
}

// AssertError waits until the page shows a field's error with this message
// (the field is the control's name; empty matches any field's).
func (p *Page) AssertError(field, message string) *Page {
	p.t.Helper()
	p.until(fmt.Sprintf("a %q error saying %q", field, message), func() bool {
		return hasError(p.doc, field, message)
	})
	return p
}

// until waits for the page to satisfy ok, as it changes.
func (p *Page) until(what string, ok func() bool) {
	p.t.Helper()
	deadline := time.After(Timeout)
	for {
		p.mu.Lock()
		done, changed := ok(), p.changed
		p.mu.Unlock()
		if done {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			p.t.Fatalf("vukatest: %s: waiting to %s, the page shows:\n%s", p.path, what, p.Text())
		}
	}
}

// Closed is why the server closed the page ("" while it is open).
func (p *Page) Closed() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// pushOf reads a click's commands for the push that sends an event: its
// handler and its literal arguments.
func pushOf(ops string) (h string, args []any, err error) {
	var cmds []json.RawMessage
	if err := json.Unmarshal([]byte(ops), &cmds); err != nil {
		return "", nil, err
	}
	for _, c := range cmds {
		var pair []json.RawMessage
		var name string
		if json.Unmarshal(c, &pair) != nil || len(pair) < 2 || json.Unmarshal(pair[0], &name) != nil || name != "push" {
			continue
		}
		var a struct {
			H    string `json:"h"`
			Args []any  `json:"args"`
		}
		if err := json.Unmarshal(pair[1], &a); err != nil {
			return "", nil, err
		}
		for _, v := range a.Args {
			if _, ok := v.(map[string]any); ok {
				return "", nil, fmt.Errorf("an argument is read from the page, which vukatest can't evaluate: %v", v)
			}
		}
		return a.H, a.Args, nil
	}
	return "", nil, nil
}
