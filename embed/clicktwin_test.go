package vuka

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vuka-lang/vuka/embed/v2/internal/twin"
	"github.com/vuka-lang/web/v2"
)

// The click twins: one page written once, built as full vuka builds it
// (internal/twin, the compiler's Go for the .vuka.html there) and as an
// embedded page (the same markup, the struct below it), opened side by
// side in Chrome and driven by the same clicks and keys. After every step
// the two must agree byte for byte: the page's markup, the values its
// fields and focus hold, the browser states the runtime keeps, and the
// frames the page sent over its socket for the step (none for a write the
// browser keeps). The one difference allowed is a handler's name in a
// frame or an event attribute (full vuka's index, embed's method name),
// which the browser sends back as it finds it.

type TwinToggles struct {
	Page
	open  State[bool]
	tab   State[string]
	count State[int]
	Saved string
}

func (p *TwinToggles) Save() error {
	p.Saved = p.tab.Get() + "/" + map[bool]string{true: "open", false: "closed"}[p.open.Get()]
	p.count.Set(len(p.Saved))
	return nil
}

func (p *TwinToggles) Reset() error { p.tab.Set("all"); p.open.Set(true); return nil }

type TwinBound struct {
	Page
	q     State[string]
	Found string
}

func (p *TwinBound) Find() error  { p.Found = "found:" + p.q.Get(); return nil }
func (p *TwinBound) Clear() error { p.q.Set(""); return nil }

type TwinDerived struct {
	Page
	qty   State[int]
	price State[int]
	total Derived[int]  `from:"qty * price"`
	over  Derived[bool] `from:"total > 100"`
}

type TwinCond struct {
	Page
	open State[bool]
	more State[bool]
}

type TwinItem struct {
	ID   int
	Name string
}

type TwinList struct {
	Page
	sel    State[int]
	Items  []TwinItem
	Picked string
}

func (p *TwinList) Mount(ctx context.Context) error {
	p.Items = []TwinItem{{1, "one"}, {2, "two"}, {3, "three"}}
	return nil
}

func (p *TwinList) Take(id int) error {
	p.Picked = strconv.Itoa(id) + "/" + strconv.Itoa(p.sel.Get())
	return nil
}

type TwinRow struct {
	ID   int
	Name string
}

type TwinRows struct {
	Page
	sel    State[int]
	open   State[bool]
	Items  []TwinRow
	Picked string
}

func (p *TwinRows) Mount(ctx context.Context) error {
	p.Items = make([]TwinRow, 200)
	for i := range p.Items {
		p.Items[i] = TwinRow{ID: i + 1, Name: "row " + strconv.Itoa(i+1)}
	}
	return nil
}

func (p *TwinRows) Take(id int) error {
	p.Picked = strconv.Itoa(id) + "/" + strconv.Itoa(p.sel.Get())
	return nil
}

var goScript = regexp.MustCompile(`(?s)\A\s*<script lang="go">.*?</script>\s*`)

// twinMarkup is a full vuka page's markup without its Go: the embedded
// page's template.
func twinMarkup(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("internal", "twin", name+".vuka.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !goScript.Match(b) {
		t.Fatalf("%s.vuka.html opens with no <script lang=\"go\">", name)
	}
	return goScript.ReplaceAll(b, nil)
}

// twinPage is one page of both builds.
type twinPage struct {
	name  string // internal/twin/<name>.vuka.html
	full  any    // its full vuka struct
	embed any    // its embedded struct
}

var twinPages = []twinPage{
	{"toggles", &twin.Toggles{}, &TwinToggles{}},
	{"bound", &twin.Bound{}, &TwinBound{}},
	{"derived", &twin.Derived{}, &TwinDerived{}},
	{"cond", &twin.Cond{}, &TwinCond{}},
	{"list", &twin.List{}, &TwinList{}},
	{"rows", &twin.Rows{}, &TwinRows{}},
}

// twinServers serves the pages as full vuka (web) and as embedded pages,
// each at /<name> of its own server.
func twinServers(t testing.TB) (full, embedded *httptest.Server) {
	t.Helper()
	a := web.New(web.Only("none"))
	fsys := fstest.MapFS{}
	var opts []Option
	for _, p := range twinPages {
		a.Live("/"+p.name, p.full)
		fsys[strings.ToLower(fmt.Sprintf("%T", p.embed)[len("*vuka."):])+".vuka.html"] = &fstest.MapFile{Data: twinMarkup(t, p.name)}
	}
	app, err := New(append([]Option{Pages(fsys)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	mux := http.NewServeMux()
	for _, p := range twinPages {
		mux.Handle("/"+p.name, app.Page(p.embed, Route("/"+p.name)))
	}
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	mux.Handle("/_vuka/", app.Runtime())
	full = httptest.NewServer(a.Handler())
	embedded = httptest.NewServer(mux)
	t.Cleanup(full.Close)
	t.Cleanup(embedded.Close)
	return full, embedded
}

// sentFrames records what a page sends after it loads: each socket frame
// and each request body, in window.__sent.
const sentFrames = `window.__sent = [];
(() => {
	const send = WebSocket.prototype.send;
	WebSocket.prototype.send = function (d) { window.__sent.push(String(d)); return send.call(this, d) };
	const f = window.fetch;
	window.fetch = function (...a) { window.__sent.push("fetch " + String(a[0]) + " " + String((a[1] || {}).body || "")); return f.apply(this, a) };
})();`

// snapshot is what a page shows and holds: its markup, the values of its
// fields, the element with the focus, and the value of each browser state
// (keys, in order).
func snapshot(keys []string) string {
	k, _ := json.Marshal(keys)
	return `JSON.stringify({
	html: document.querySelector("section").outerHTML,
	fields: [...document.querySelectorAll("input, textarea, select")].map((e) => e.type == "checkbox" ? e.checked : e.value),
	focus: document.activeElement ? document.activeElement.className : "",
	states: ` + string(k) + `.map((s) => JSON.stringify(window.vuka.states.read({s}))),
})`
}

// The differences the twins hold apart on purpose, each an encoding of the
// same behaviour, which sameHTML and sameFrame take out before comparing:
//
//   - a handler's name: full vuka writes an index (c1:0, c1:1:0 in a loop's
//     row), embed the method's name (c1:Save, c1:Take:1), sent back as found;
//   - a call with no state writes before it: full vuka writes a chain of one
//     push (data-vk-js-click), embed the plain event (data-vk-on-click); a
//     loop row's argument rides the push's args in full vuka, the target's
//     name in embed. Both send one event frame for the click;
//   - "sy": embed syncs every browser state, full vuka only the states its
//     Go reads: the binding of a state no method reads carries "sy" in
//     embed, and its dirty value rides embed's events (frameStates checks
//     those are the only extra states sent, with the same values); the
//     engine also marks the state writes of a chain synced, which full
//     vuka's chains leave to the bindings;
//   - a class binding: full vuka lists the element's own classes in it, as
//     true, embed only the toggles.
var (
	pushOnly    = regexp.MustCompile(`data-vk-js-click="\[\["push",\{"h":"(c\d+):[^"]*"(,"args":\[[^\]]*\])?\}\]\]"`)
	handlerAttr = regexp.MustCompile(`data-vk-on-([a-z]+)="(c\d+):[^"]*"`)
	handlerRef  = regexp.MustCompile(`"h":"(c\d+):[^"]*"`)
	syncMark    = regexp.MustCompile(`,"sy":1|"sy":1,`)
	version     = regexp.MustCompile(`"ver":\d+`)
	classTrue   = regexp.MustCompile(`([{,])"([A-Za-z_-][A-Za-z0-9_-]+|[a-hj-z])":true(,)?`)
	classAttr   = regexp.MustCompile(`data-vk-b-class="[^"]*"`)
)

// sameHTML is a page's markup, unescaped, without the differences above.
func sameHTML(s string) string {
	s = classAttr.ReplaceAllStringFunc(s, func(a string) string {
		a = html.UnescapeString(a)
		for {
			b := classTrue.ReplaceAllStringFunc(a, func(m string) string {
				if sm := classTrue.FindStringSubmatch(m); sm[1] == "{" {
					return "{"
				} else {
					return sm[3]
				}
			})
			if b == a {
				return strings.ReplaceAll(strings.ReplaceAll(a, "{,", "{"), `"`, "&quot;")
			}
			a = b
		}
	})
	s = html.UnescapeString(s)
	s = pushOnly.ReplaceAllString(s, `data-vk-on-click="$1:H"`)
	s = handlerAttr.ReplaceAllString(s, `data-vk-on-$1="$2:H"`)
	s = handlerRef.ReplaceAllString(s, `"h":"$1:H"`)
	return syncMark.ReplaceAllString(s, "")
}

// versions is markup with its states' versions numbered in the order they
// show: a version counts the server's writes on a counter the process
// shares, so the twins compare their order, not their numbers.
func versions(s string) string {
	seen := map[string]string{}
	return version.ReplaceAllStringFunc(s, func(v string) string {
		if seen[v] == "" {
			seen[v] = `"ver":V` + strconv.Itoa(len(seen)+1)
		}
		return seen[v]
	})
}

// unsynced is markup with the references to state k left at its key: a
// state embed syncs and full vuka doesn't renders, after a server reply,
// with the value the browser sent (and its version) in embed and with its
// first value in full vuka; the browser shows the same either way.
func unsynced(s, k string) string {
	return regexp.MustCompile(`\{[^{}]*"s":"`+k+`"[^{}]*\}`).ReplaceAllString(s, `{"s":"`+k+`"}`)
}

// frame is a frame as the twins compare it: its handler and argument
// encoding out, its states apart.
type frame struct {
	text   string
	states map[string]json.RawMessage
}

func sameFrame(raw string) frame {
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &m) != nil {
		return frame{text: raw}
	}
	var st map[string]json.RawMessage
	json.Unmarshal(m["states"], &st)
	delete(m, "states")
	delete(m, "args")
	if string(m["value"]) == `""` {
		delete(m, "value")
	}
	if _, ok := m["target"]; ok {
		m["target"] = json.RawMessage(`"H"`)
	}
	b, _ := json.Marshal(m)
	return frame{string(b), st}
}

// twinStep is one interaction, run on both pages, and the condition that
// says it settled.
type twinStep struct {
	do      string // JavaScript run in the page
	settled string // a JavaScript condition: the step's effect shows
	frames  int    // the frames it sends: 0 for a write the browser keeps
}

func tap(sel string) string {
	return `document.querySelector(` + strconv.Quote(sel) + `).click()`
}

func typeInto(sel, text string) string {
	return `(() => { const e = document.querySelector(` + strconv.Quote(sel) + `); e.focus(); for (const c of ` + strconv.Quote(text) + `) { e.value += c; e.dispatchEvent(new InputEvent("input", {bubbles: true, data: c, inputType: "insertText"})) } })()`
}

func text(sel, want string) string {
	return `document.querySelector(` + strconv.Quote(sel) + `).textContent == ` + strconv.Quote(want)
}

func row(id int, sel string) string { return `[data-id="` + strconv.Itoa(id) + `"] ` + sel }

var twinScripts = map[string][]twinStep{
	"rows": {
		{tap(row(150, ".pick")), `document.querySelector('[data-id="150"]').classList.contains("active")`, 0},
		{tap(".toggle"), `!document.querySelector(".details").hidden && document.querySelector(".details").textContent == "Selected 150"`, 0},
		{tap(row(7, ".take")), text(".picked", "7/150"), 1},
		{tap(row(200, ".pick")) + `; ` + tap(row(3, ".pick")), `document.querySelector('[data-id="3"]').getAttribute("aria-selected") == "true" && !document.querySelector('[data-id="150"]').classList.contains("active")`, 0},
		{tap(row(200, ".take")), text(".picked", "200/3"), 1},
	},
	"toggles": {
		{tap(".details"), `!document.querySelector(".panel").hidden && document.querySelector(".panel").classList.contains("selected")`, 0},
		{tap(".inc") + `; ` + tap(".inc"), text(".inc", "Count: 2"), 0},
		{tap(".toggle"), `document.querySelector(".panel").hidden`, 0},
		{tap(".toggle"), `!document.querySelector(".panel").hidden`, 0},
		{tap(".save"), text(".saved", "details/open") + ` && ` + text(".inc", "Count: 12"), 1},
		{tap(".inc"), text(".inc", "Count: 13"), 0},
		{tap(".close-save"), text(".saved", "details/closed") + ` && document.querySelector(".panel").hidden && ` + text(".inc", "Count: 14"), 1},
		{tap(".reset"), text(".tab", "all") + ` && !document.querySelector(".panel").hidden`, 1},
		{tap(".details"), text(".tab", "details"), 0},
	},
	"bound": {
		{tap(".tea"), text(".echo", "tea") + ` && document.querySelector(".q").value == "tea"`, 0},
		{tap(".find"), text(".found", "found:tea"), 1},
		{tap(".cake"), text(".echo", "cake"), 0},
		{tap(".clear"), text(".echo", "") + ` && document.querySelector(".q").value == ""`, 1},
		{typeInto(".q", "x"), `document.querySelector(".q").value == "x"`, 0},
		{tap(".tea"), `document.querySelector(".q").value == "tea"`, 0},
		{tap(".find"), text(".found", "found:tea"), 1},
	},
	"derived": {
		{tap(".more") + `; ` + tap(".more") + `; ` + tap(".dear"), text(".total", "60") + ` && !document.querySelector(".total").classList.contains("over")`, 0},
		{tap(".more") + `; ` + tap(".more"), text(".total", "120") + ` && document.querySelector(".total").classList.contains("over") && !document.querySelector(".warn").hidden`, 0},
		{tap(".less") + `; ` + tap(".less"), text(".total", "60") + ` && document.querySelector(".warn").hidden`, 0},
	},
	"cond": {
		{tap(".open"), `!document.querySelector(".a").hidden && document.querySelector(".c").hidden && document.querySelector(".d").classList.contains("on")`, 0},
		{tap(".more"), `!!document.querySelector(".b") && document.querySelector(".b").offsetParent !== null`, 0},
		{tap(".open"), `document.querySelector(".a").hidden && !document.querySelector(".c").hidden`, 0},
		{tap(".more"), `!document.querySelector(".d").classList.contains("on")`, 0},
	},
	"list": {
		{tap(".pick-two"), `document.querySelectorAll("li")[1].classList.contains("active") && ` + text(".sel", "2"), 0},
		{tap(".pick-three"), `document.querySelectorAll("li")[2].getAttribute("aria-selected") == "true" && !document.querySelectorAll("li")[1].classList.contains("active")`, 0},
		{tap(".take-one"), text(".picked", "1/3"), 1},
		{tap(".pick-one"), text(".sel", "1"), 0},
		{tap(".take-two"), text(".picked", "2/1"), 1},
	},
}

// twinState is a page's snapshot, decoded.
type twinState struct {
	HTML   string   `json:"html"`
	Fields []any    `json:"fields"`
	Focus  string   `json:"focus"`
	States []string `json:"states"`
}

// stateKeys are a page's browser states in the order they first show in
// its markup, and a replacer naming each by that order: full vuka keys a
// state by a hash of its field, embed by the field's name, a spelling the
// browser only sends back.
func (p *tab) stateKeys(t *testing.T) ([]string, *strings.Replacer) {
	t.Helper()
	html := p.str(`document.querySelector("section").outerHTML`)
	var keys, r []string
	seen := map[string]bool{}
	for _, m := range twinStateKey.FindAllStringSubmatch(html, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			keys = append(keys, m[1])
			r = append(r, m[1], "S"+strconv.Itoa(len(keys)))
		}
	}
	return keys, strings.NewReplacer(r...)
}

var twinStateKey = regexp.MustCompile(`&quot;s&quot;:&quot;(c\d+:[a-z0-9]+:\d+)&quot;`)

func (p *tab) snap(t *testing.T, keys []string, names *strings.Replacer) twinState {
	t.Helper()
	var s twinState
	if err := json.Unmarshal([]byte(p.str(snapshot(keys))), &s); err != nil {
		t.Fatalf("snapshot: %v (logs: %s)", err, p.str("window.__logs"))
	}
	s.HTML = sameHTML(names.Replace(s.HTML))
	return s
}

// takeSent is the frames a page sent since the last call, settled: it
// waits until n arrived (and a moment for any more).
func (p *tab) takeSent(t *testing.T, n int, keys *strings.Replacer) []frame {
	t.Helper()
	if n > 0 {
		p.wait(`window.__sent.length >= ` + strconv.Itoa(n))
	}
	time.Sleep(50 * time.Millisecond)
	var out []frame
	v, err := p.eval(`window.__sent.splice(0)`)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.([]any) {
		out = append(out, sameFrame(keys.Replace(f.(string))))
	}
	return out
}

func TestClickTwins(t *testing.T) {
	full, embedded := twinServers(t)
	for _, p := range twinPages {
		t.Run(p.name, func(t *testing.T) {
			c := launchChrome(t)
			open := func(base string) *tab {
				tb := c.open(t)
				tb.do("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": sentFrames})
				tb.goTo(base + "/" + p.name)
				tb.wait(joined)
				tb.takeSent(t, 0, strings.NewReplacer())
				return tb
			}
			f, e := open(full.URL), open(embedded.URL)
			fkeys, fk := f.stateKeys(t)
			ekeys, ek := e.stateKeys(t)
			extra := map[string]string{}
			compare := func(step string) {
				t.Helper()
				fs, es := f.snap(t, fkeys, fk), e.snap(t, ekeys, ek)
				for k := range extra {
					fs.HTML, es.HTML = unsynced(fs.HTML, k), unsynced(es.HTML, k)
				}
				fs.HTML, es.HTML = versions(fs.HTML), versions(es.HTML)
				if fs.HTML != es.HTML {
					t.Errorf("%s: the markup differs\nfull:  %s\nembed: %s", step, fs.HTML, es.HTML)
				}
				fj, _ := json.Marshal([]any{fs.Fields, fs.Focus, fs.States})
				ej, _ := json.Marshal([]any{es.Fields, es.Focus, es.States})
				if string(fj) != string(ej) {
					t.Errorf("%s: the fields, focus or states differ\nfull:  %s\nembed: %s", step, fj, ej)
				}
			}
			compare("loaded")
			defer func() {
				if len(extra) > 0 {
					t.Logf("embed's events carried states full vuka doesn't sync (no method reads them): %v", extra)
				}
			}()
			for i, s := range twinScripts[p.name] {
				step := fmt.Sprintf("step %d (%s)", i+1, s.do)
				for _, tb := range []*tab{f, e} {
					// a tab behind another gets no animation frames, which
					// a transition's end waits for
					tb.do("Page.bringToFront", nil)
					if _, err := tb.eval(s.do); err != nil {
						t.Fatal(err)
					}
					tb.wait(s.settled + ` && !document.querySelector("[data-enter], [data-leave]")`)
				}
				ff, ef := f.takeSent(t, s.frames, fk), e.takeSent(t, s.frames, ek)
				if len(ff) != s.frames {
					t.Errorf("%s: full vuka sent %d frames, want %d: %q", step, len(ff), s.frames, ff)
				}
				if len(ef) != len(ff) {
					t.Errorf("%s: embed sent %d frames, full vuka %d: %+v", step, len(ef), len(ff), ef)
				}
				for i := range min(len(ff), len(ef)) {
					if ff[i].text != ef[i].text {
						t.Errorf("%s: frame %d differs\nfull:  %s\nembed: %s", step, i, ff[i].text, ef[i].text)
					}
					for k, v := range ff[i].states {
						if string(ef[i].states[k]) != string(v) {
							t.Errorf("%s: frame %d carries %s as %s, full vuka as %s", step, i, k, ef[i].states[k], v)
						}
					}
					for k, v := range ef[i].states {
						if _, ok := ff[i].states[k]; !ok {
							extra[k] = string(v)
						}
					}
				}
				compare(step)
			}
		})
	}
}
