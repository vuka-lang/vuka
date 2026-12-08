package vuka

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// The examples of docs/ui/state.md, as embed pages: the same markup, the
// same behaviour, the struct beside it instead of a script.

// SigTabs is "Declaring Browser State": three states, written by buttons
// with no round trip.
type SigTabs struct {
	Page
	open  State[bool]
	tab   State[string]
	count State[int]
	Saved string
	Seen  string
}

// Save reads what the browser holds and writes one state back.
func (p *SigTabs) Save() error {
	p.Saved = p.tab.Get() + "/" + map[bool]string{true: "open", false: "closed"}[p.open.Get()]
	p.open.Set(false)
	return nil
}

func (p *SigTabs) Reset() error { p.tab.Set("all"); p.count.Set(0); return nil }

var sigFS = fstest.MapFS{
	"sigtabs.vuka.html": {Data: []byte(`<section>
  <button class="toggle" onClick={open = !open}>Toggle</button>
  <button class="details" onClick={tab = "details"; open = true}>Details</button>
  <button class="inc" onClick={count++}>Count: {count}</button>
  <div class="panel" hidden={!open} class:selected={tab == "details"}>Details</div>
  <button class="save" onClick={Save()}>Save</button>
  <button class="reset" onClick={Reset()}>Reset</button>
  <p class="saved">{Saved}</p>
  <p class="tab">{tab}</p>
</section>`)},
}

func sigServer(t *testing.T, fs fstest.MapFS, page any, path string, opts ...Option) *httptest.Server {
	t.Helper()
	app, err := New(append([]Option{Pages(fs)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	mux := http.NewServeMux()
	mux.Handle(path, app.Page(page))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// frames counts what a page sends after it joined: socket frames and
// requests.
const frames = `window.__frames = 0;
(() => {
	const send = WebSocket.prototype.send;
	WebSocket.prototype.send = function (d) { window.__frames++; return send.call(this, d) };
	const f = window.fetch;
	window.fetch = function (...a) { window.__frames++; return f.apply(this, a) };
})();`

// joined is a page whose runtime has joined its live connection: before it,
// an event is dropped, as a page not yet live takes none.
const joined = `document.documentElement.getAttribute("data-vk-state") == "connected"`

func sigTab(t *testing.T, url string) *tab {
	t.Helper()
	tb := launchChrome(t).open(t)
	tb.do("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": frames})
	tb.goTo(url)
	tb.wait(joined)
	tb.eval(`window.__frames = 0`)
	return tb
}

func TestStateManifest(t *testing.T) {
	app, err := New(Pages(sigFS))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&SigTabs{})
	mb, err := app.Manifest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := string(mb)
	for _, want := range []string{
		`"open":{"initial":false,"kind":"signal","sync":true}`,
		`"tab":{"initial":"","kind":"signal","sync":true}`,
		`"count":{"initial":0,"kind":"signal","sync":true}`,
		`"Saved":{"kind":"string"}`,
	} {
		if !strings.Contains(m, want) {
			t.Errorf("the manifest lacks %s:\n%s", want, m)
		}
	}
}

// A browser-only write sends nothing; the dirty values ride the next event,
// a method reads them, and what it writes comes back.
func TestStateBrowserOnlyAndSynced(t *testing.T) {
	srv := sigServer(t, sigFS, &SigTabs{}, "/sigtabs")
	tb := sigTab(t, srv.URL+"/sigtabs")
	tb.eval(`document.querySelector(".details").click()`)
	tb.wait(`!document.querySelector(".panel").hidden && document.querySelector(".panel").classList.contains("selected")`)
	tb.eval(`document.querySelector(".inc").click(); document.querySelector(".inc").click()`)
	tb.wait(`document.querySelector(".inc").textContent == "Count: 2"`)
	tb.eval(`document.querySelector(".toggle").click()`)
	tb.wait(`document.querySelector(".panel").hidden`)
	tb.eval(`document.querySelector(".toggle").click()`)
	time.Sleep(100 * time.Millisecond)
	if got := tb.str(`window.__frames`); got != "0" {
		t.Fatalf("browser-only writes sent %s frames", got)
	}
	// Save reads tab and open as the browser holds them, and closes the panel
	tb.eval(`document.querySelector(".save").click()`)
	tb.wait(`document.querySelector(".saved").textContent == "details/open"`)
	tb.wait(`document.querySelector(".panel").hidden`)
	if got := tb.str(`document.querySelector(".inc").textContent`); got != "Count: 2" {
		t.Fatalf("the browser's count survives the patch: %s", got)
	}
	// the host's write is the value now: the next write is the browser's again
	tb.eval(`document.querySelector(".toggle").click()`)
	tb.wait(`!document.querySelector(".panel").hidden`)
	tb.eval(`document.querySelector(".save").click()`)
	tb.wait(`document.querySelector(".saved").textContent == "details/open"`)
	tb.eval(`document.querySelector(".reset").click()`)
	tb.wait(`document.querySelector(".inc").textContent == "Count: 0"`)
	if got := tb.str(`document.querySelector(".panel").classList.contains("selected")`); got != "false" {
		t.Fatalf("the host's write of tab didn't reach the class binding: %s", tb.str(`document.querySelector(".panel").outerHTML`))
	}
	if logs := tb.str(`window.__logs`); logs != "" {
		t.Fatalf("the page logged: %s", logs)
	}
}

// SigNotify tells its methods what the browser writes: tab paced by a
// debounce, page at once.
type SigNotify struct {
	Page
	tab  State[string] `notify:"OnTab" debounce:"150ms"`
	page State[int]    `notify:"OnPage"`
	Seen []string
	Hits int
}

func (p *SigNotify) OnTab(tab string) error { p.Seen = append(p.Seen, tab); return nil }

func (p *SigNotify) OnPage(ctx context.Context, n int) error { p.Hits += n; return nil }

// Quiet writes a state: the server knows what it wrote, so nothing is called.
func (p *SigNotify) Quiet() error { p.tab.Set("quiet"); return nil }

var notifyFS = fstest.MapFS{
	"signotify.vuka.html": {Data: []byte(`<nav>
  <button class="a" onClick={tab = "a"}>a</button>
  <button class="b" onClick={tab = "b"}>b</button>
  <button class="c" onClick={tab = "c"}>c</button>
  <button class="next" onClick={page++}>next</button>
  <button class="quiet" onClick={Quiet()}>quiet</button>
  <p class="tab">{tab}</p>
  <p class="hits">{Hits}</p>
  <p class="seen">
    for _, s := range Seen {
      <i>{s}</i>
    }
  </p>
</nav>`)},
}

func TestStateNotifyPacedAndQuietOnServerWrites(t *testing.T) {
	srv := sigServer(t, notifyFS, &SigNotify{}, "/signotify")
	tb := sigTab(t, srv.URL+"/signotify")
	tb.eval(`for (const c of ["a", "b", "c"]) document.querySelector("." + c).click()`)
	tb.wait(`document.querySelector(".seen").textContent == "c"`)
	time.Sleep(400 * time.Millisecond)
	if got := tb.str(`document.querySelector(".seen").textContent`); got != "c" {
		t.Fatalf("a debounced notify calls once with the last value: %q", got)
	}
	tb.eval(`document.querySelector(".next").click(); document.querySelector(".next").click()`)
	tb.wait(`document.querySelector(".hits").textContent == "3"`)
	tb.eval(`document.querySelector(".quiet").click()`)
	tb.wait(`document.querySelector(".tab").textContent == "quiet"`)
	time.Sleep(400 * time.Millisecond)
	if got := tb.str(`document.querySelector(".seen").textContent`); got != "c" {
		t.Fatalf("a server write calls nothing: %q", got)
	}
	if logs := tb.str(`window.__logs`); logs != "" {
		t.Fatalf("the page logged: %s", logs)
	}
}

// SigKept keeps its states in the browser, and shares one across tabs.
type SigKept struct {
	Page
	Theme State[string] `keep:"theme" default:"\"light\""`
	Side  State[bool]   `keep:"side" shared:"true"`
}

var keptFS = fstest.MapFS{
	"sigkept.vuka.html": {Data: []byte(`<div data-theme={Theme}>
  <button class="dark" onClick={Theme = "dark"}>dark</button>
  <button class="side" onClick={Side = !Side}>side</button>
  <p class="theme">{Theme}</p>
  <aside class="aside" hidden={!Side}>menu</aside>
</div>`)},
}

func TestStateKeptAndShared(t *testing.T) {
	srv := sigServer(t, keptFS, &SigKept{}, "/sigkept")
	b := launchChrome(t)
	one := b.open(t)
	one.goTo(srv.URL + "/sigkept")
	one.wait(joined)
	two := b.open(t)
	two.goTo(srv.URL + "/sigkept")
	two.wait(joined)
	one.eval(`document.querySelector(".dark").click(); document.querySelector(".side").click()`)
	one.wait(`localStorage.getItem("vuka:theme") == '"dark"' && localStorage.getItem("vuka:side") == "true"`)
	// the shared state reaches the page's other tab as its own write
	two.wait(`!document.querySelector(".aside").hidden`)
	if got := two.str(`document.querySelector(".theme").textContent`); got != "light" {
		t.Fatalf("a kept state that isn't shared stays the tab's own: %s", got)
	}
	// a page loaded again starts with the kept value
	three := b.open(t)
	three.goTo(srv.URL + "/sigkept")
	three.wait(`document.querySelector(".theme") && document.querySelector(".theme").textContent == "dark"`)
	three.wait(`!document.querySelector(".aside").hidden`)
}

// SigCart derives its total from its states.
type SigCart struct {
	Page
	Count State[int]
	Price State[int]    `default:"7"`
	Total Derived[int]  `from:"Count * Price"`
	Over  Derived[bool] `from:"Total > 20"`
}

var cartFS = fstest.MapFS{
	"sigcart.vuka.html": {Data: []byte(`<section>
  <button class="add" onClick={Count++}>Add one</button>
  <p class="total" class:over={Over}>{Total}</p>
  <p class="flag" hidden={!Over}>over</p>
</section>`)},
}

func TestStateDerived(t *testing.T) {
	srv := sigServer(t, cartFS, &SigCart{}, "/sigcart")
	if got := getPage(t, srv.URL+"/sigcart"); !strings.Contains(got, `<vk-t data-vk-b=`) || !strings.Contains(got, `>0</vk-t>`) {
		t.Fatalf("the server renders the derived value from the initial states:\n%s", got)
	}
	tb := sigTab(t, srv.URL+"/sigcart")
	tb.eval(`document.querySelector(".add").click(); document.querySelector(".add").click()`)
	tb.wait(`document.querySelector(".total").textContent == "14" && document.querySelector(".flag").hidden`)
	tb.eval(`document.querySelector(".add").click()`)
	tb.wait(`document.querySelector(".total").textContent == "21" && !document.querySelector(".flag").hidden && document.querySelector(".total").classList.contains("over")`)
	if got := tb.str(`window.__frames`); got != "0" {
		t.Fatalf("derived values are the browser's: %s frames", got)
	}
}

// SigLike predicts its write, and the browser puts it back when the
// host refuses the push.
type SigLike struct {
	Page
	liked State[bool]
	Fail  bool
	Likes int
}

func (p *SigLike) Like() error {
	if p.Fail {
		return &errText{"refused"}
	}
	p.Likes++
	return nil
}

func (p *SigLike) Break() error { p.Fail = true; return nil }

type errText struct{ s string }

func (e *errText) Error() string { return e.s }

var likeFS = fstest.MapFS{
	"siglike.vuka.html": {Data: []byte(`<main>
  <button class="like" onClick.optimistic={liked = !liked; Like()}>like</button>
  <button class="break" onClick={Break()}>break</button>
  <p class="liked">{liked}</p>
  <p class="likes">{Likes}</p>
</main>`)},
}

func TestStateOptimisticRollsBack(t *testing.T) {
	srv := sigServer(t, likeFS, &SigLike{}, "/siglike")
	tb := sigTab(t, srv.URL+"/siglike")
	tb.eval(`document.querySelector(".like").click()`)
	tb.wait(`document.querySelector(".liked").textContent == "true" && document.querySelector(".likes").textContent == "1"`)
	tb.eval(`document.querySelector(".break").click()`)
	tb.wait(`document.querySelector(".break")`)
	tb.eval(`document.querySelector(".like").click()`)
	// the write is put back with the error: without .optimistic a refused
	// push leaves it, and liked would be false
	time.Sleep(500 * time.Millisecond)
	if got := tb.str(`document.querySelector(".liked").textContent`); got != "true" {
		t.Fatalf("the refused write isn't put back: %q", got)
	}
}

// SigShow shows and hides by a state, renders a region when first shown,
// teleports, forgets content and keeps a value shown once.
type SigShow struct {
	Page
	open     State[bool]
	Greeting string
	Rows     []string
	Token    string
	Mounted  int
}

func (p *SigShow) Mount() error { p.Greeting = "hello"; p.Rows = []string{"a"}; return nil }

func (p *SigShow) Grow() error { p.Rows = append(p.Rows, "b"); return nil }

func (p *SigShow) Mint() error { p.Token = "s3cret"; return nil }

func (p *SigShow) Forget() error { p.Token = ""; return nil }

var showFS = fstest.MapFS{
	"sigshow.vuka.html": {Data: []byte(`<main>
  <button class="t" onClick={open = !open}>t</button>
  <ul class="a" show={open} transition={ui.Fade(100 * time.Millisecond)}><li>one</li></ul>
  <ui.Show when={open}><p class="b">b</p></ui.Show>
  <ui.Teleport to="body"><div class="tele">moved</div></ui.Teleport>
  <ui.Lazy when={open}><p class="late">{Greeting}</p></ui.Lazy>
  <ui.Temporary of={Rows}>
    <ul class="rows">
      for _, r := range Rows {
        <li>{r}</li>
      }
    </ul>
  </ui.Temporary>
  <button class="grow" onClick={Grow()}>grow</button>
  <button class="mint" onClick={Mint()}>mint</button>
  <button class="forget" onClick={Forget()}>forget</button>
  <ui.ShowOnce id="tok" key={Token} class="once"><code class="tok">{Token}</code></ui.ShowOnce>
</main>`)},
}

func TestStateShowLazyTeleportTemporaryOnce(t *testing.T) {
	srv := sigServer(t, showFS, &SigShow{}, "/sigshow")
	if got := getPage(t, srv.URL+"/sigshow"); strings.Contains(got, `class="late"`) {
		t.Fatalf("a lazy region isn't rendered with the page:\n%s", got)
	}
	tb := sigTab(t, srv.URL+"/sigshow")
	if tb.str(`document.querySelector(".a").hidden`) != "true" || tb.str(`document.querySelector(".b").closest("vk-show").hidden`) != "true" {
		t.Fatalf("hidden while the state doesn't hold: %s", tb.str(`document.body.innerHTML`))
	}
	if tb.str(`document.querySelector(".late")`) != "null" {
		t.Fatal("the lazy content rendered before it was shown")
	}
	tb.eval(`document.querySelector(".t").click()`)
	tb.wait(`!document.querySelector(".a").hidden && !document.querySelector(".b").closest("vk-show").hidden`)
	tb.wait(`document.querySelector(".late") && document.querySelector(".late").textContent == "hello"`)
	if tb.str(`document.querySelector(".a").getAttribute("data-vk-transition") != null`) != "true" {
		t.Fatal("the transition attribute is missing")
	}
	tb.wait(`document.querySelector(".tele").closest("vk-teleport") && document.querySelector(".tele").closest("vk-teleport").parentElement == document.body`)
	// temporary: sent when its value changes
	tb.eval(`document.querySelector(".grow").click()`)
	tb.wait(`document.querySelectorAll(".rows li").length == 2`)
	// show once: kept after the server forgets it
	tb.eval(`document.querySelector(".mint").click()`)
	tb.wait(`document.querySelector(".tok") && document.querySelector(".tok").textContent == "s3cret"`)
	tb.eval(`document.querySelector(".forget").click()`)
	time.Sleep(400 * time.Millisecond)
	if got := tb.str(`document.querySelector(".tok") && document.querySelector(".tok").textContent`); got != "s3cret" {
		t.Fatalf("the browser keeps what it was shown once: %q", got)
	}
	if logs := tb.str(`window.__logs`); logs != "" {
		t.Fatalf("the page logged: %s", logs)
	}
}

// SigMods runs event modifiers in the browser before the handler.
type SigMods struct {
	Page
	Added []string
	Once  int
	Found string
}

func (p *SigMods) Add(s string) error { p.Added = append(p.Added, s); return nil }

func (p *SigMods) Start() error { p.Once++; return nil }

func (p *SigMods) Search(q string) error { p.Found = q; return nil }

var modsFS = fstest.MapFS{
	"sigmods.vuka.html": {Data: []byte(`<form class="f">
  <input class="add" onKeydown.enter.prevent={Add(this.value)} />
  <input class="search" onInput.debounce.100ms={Search(this.value)} />
  <button type="button" class="once" onClick.once={Start()}>start</button>
  <p class="added">{len(Added)}</p>
  <p class="started">{Once}</p>
  <p class="found">{Found}</p>
</form>`)},
}

func TestStateEventModifiers(t *testing.T) {
	srv := sigServer(t, modsFS, &SigMods{}, "/sigmods")
	tb := sigTab(t, srv.URL+"/sigmods")
	// a key that isn't enter does nothing; enter adds and its default is prevented
	tb.eval(`(() => {
		const i = document.querySelector(".add");
		i.value = "x";
		i.dispatchEvent(new KeyboardEvent("keydown", {key: "a", bubbles: true, cancelable: true}));
		window.__prevented = !i.dispatchEvent(new KeyboardEvent("keydown", {key: "Enter", bubbles: true, cancelable: true}));
	})()`)
	tb.wait(`document.querySelector(".added").textContent == "1"`)
	if tb.str(`window.__prevented`) != "true" {
		t.Fatal(".prevent didn't prevent the default")
	}
	tb.eval(`(() => { const b = document.querySelector(".once"); b.click(); b.click(); b.click() })()`)
	tb.wait(`document.querySelector(".started").textContent == "1"`)
	time.Sleep(300 * time.Millisecond)
	if got := tb.str(`document.querySelector(".started").textContent`); got != "1" {
		t.Fatalf(".once runs the handler once: %s", got)
	}
	tb.eval(`(() => {
		const s = document.querySelector(".search");
		for (const v of ["a", "ab", "abc"]) { s.value = v; s.dispatchEvent(new Event("input", {bubbles: true})) }
	})()`)
	tb.wait(`document.querySelector(".found").textContent == "abc"`)
}

// SigModal takes its page's state: the page and the dialog write the one
// value.
type SigModal struct {
	Component
	Show State[bool]
}

// SigPanel is a live component taking the same state, and closing it from
// the server.
type SigPanel struct {
	Component
	Show   State[bool]
	closed int
}

func (p *SigPanel) Close() error { p.closed++; p.Show.Set(false); return nil }

type SigDialogPage struct {
	Page
	open     State[bool]
	Archived int
}

func (p *SigDialogPage) Archive() error { p.Archived++; p.open.Set(false); return nil }

var dialogFS = fstest.MapFS{
	"sigdialogpage.vuka.html": {Data: []byte(`<main>
  <button class="open" onClick={open = true}>Archive…</button>
  <components.SigModal show={open}>
    <p>Archive every shipped order?</p>
    <button class="archive" onClick={Archive()}>Archive</button>
  </components.SigModal>
  <components.SigPanel show={open}/>
  <p class="o">{open}</p>
  <p class="n">{Archived}</p>
</main>`)},
	"components/sig-modal.vuka.html": {Data: []byte(`<div class="modal" show={Show}>
  {children}
  <button class="close" onClick={Show = false}>Close</button>
</div>`)},
	"components/sig-panel.vuka.html": {Data: []byte(`<aside class="panel" show={Show}>
  <button class="pclose" onClick={Close()}>Close</button>
  <i class="pc">{closed}</i>
</aside>`)},
}

func TestStatePassedToChildren(t *testing.T) {
	srv := sigServer(t, dialogFS, &SigDialogPage{}, "/sigdialogpage", Components(&SigModal{}, &SigPanel{}))
	tb := sigTab(t, srv.URL+"/sigdialogpage")
	hidden := func(sel string) string { return tb.str(`document.querySelector("` + sel + `").hidden`) }
	if hidden(".modal") != "true" || hidden(".panel") != "true" {
		t.Fatalf("hidden while the page's state doesn't hold: %s", tb.str(`document.body.innerHTML`))
	}
	tb.eval(`document.querySelector(".open").click()`)
	tb.wait(`!document.querySelector(".modal").hidden && !document.querySelector(".panel").hidden`)
	// the dialog's Close writes the page's state, which hides the panel too
	tb.eval(`document.querySelector(".close").click()`)
	tb.wait(`document.querySelector(".modal").hidden && document.querySelector(".panel").hidden && document.querySelector(".o").textContent == "false"`)
	if got := tb.str(`window.__frames`); got != "0" {
		t.Fatalf("a child's write of the page's state sent %s frames", got)
	}
	// the live panel's method writes it from the server
	tb.eval(`document.querySelector(".open").click()`)
	tb.wait(`!document.querySelector(".panel").hidden`)
	tb.eval(`document.querySelector(".pclose").click()`)
	tb.wait(`document.querySelector(".panel").hidden && document.querySelector(".modal").hidden && document.querySelector(".pc").textContent == "1"`)
	// the page's method too, after the browser wrote it
	tb.eval(`document.querySelector(".open").click()`)
	tb.wait(`!document.querySelector(".modal").hidden`)
	tb.eval(`document.querySelector(".archive").click()`)
	tb.wait(`document.querySelector(".n").textContent == "1" && document.querySelector(".modal").hidden && document.querySelector(".panel").hidden`)
	if logs := tb.str(`window.__logs`); logs != "" {
		t.Fatalf("the page logged: %s", logs)
	}
}

// SigBadge shares its page's theme by name.
type SigBadge struct {
	Component
	theme State[string] `scope:"page" default:"\"light\""`
}

type SigThemePage struct {
	Page
	theme State[string] `scope:"page" default:"\"light\""`
}

var themeFS = fstest.MapFS{
	"sigthemepage.vuka.html": {Data: []byte(`<main>
  <button class="dark" onClick={theme = "dark"}>dark</button>
  <p class="page">{theme}</p>
  <components.SigBadge/>
</main>`)},
	"components/sig-badge.vuka.html": {Data: []byte(`<b class="badge">{theme}</b>`)},
}

func TestStatePageScope(t *testing.T) {
	srv := sigServer(t, themeFS, &SigThemePage{}, "/sigthemepage", Components(&SigBadge{}))
	page := getPage(t, srv.URL+"/sigthemepage")
	if strings.Count(page, `&#34;s&#34;:&#34;g:theme&#34;`) < 2 {
		t.Fatalf("the page and its component read one key:\n%s", page)
	}
	tb := sigTab(t, srv.URL+"/sigthemepage")
	tb.eval(`document.querySelector(".dark").click()`)
	tb.wait(`document.querySelector(".badge").textContent == "dark" && document.querySelector(".page").textContent == "dark"`)
	if got := tb.str(`window.__frames`); got != "0" {
		t.Fatalf("sent %s frames", got)
	}
}

func TestStateDeclarationErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		proto any
		want  string
	}{
		"a notify nobody has":   {&BadNotify{}, `notify:"OnTab" is no method of BadNotify`},
		"a notify's argument":   {&BadNotifyArg{}, `notify:"OnTab" takes the state's value, a string`},
		"a derived's reads":     {&BadDerived{}, `Cunt isn't a signal of the struct; did you mean Count?`},
		"a derived's operation": {&BadDerivedOp{}, `the browser runs !, -, &&, ||`},
		"a duplicate key":       {&KeptA{}, `each key names one field`},
		"a pace without notify": {&BadPace{}, "pace a notify"},
		"a page-scoped notify":  {&BadScope{}, "calls no method"},
	} {
		t.Run(name, func(t *testing.T) {
			opts := []Option{Pages(fstest.MapFS{"x.vuka.html": {Data: []byte(`<p>x</p>`)}})}
			app, err := New(opts...)
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close(context.Background())
			app.Page(tc.proto, Route("/a"), File("x"))
			if _, ok := tc.proto.(*KeptA); ok {
				app.Page(&KeptB{}, Route("/b"), File("x"))
			}
			err = app.Ready(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

type BadNotify struct {
	Page
	tab State[string] `notify:"OnTab"`
}

type BadNotifyArg struct {
	Page
	tab State[string] `notify:"OnTab"`
}

func (p *BadNotifyArg) OnTab(n int) error { return nil }

type BadDerived struct {
	Page
	Count State[int]
	Twice Derived[int] `from:"Cunt * 2"`
}

type BadDerivedOp struct {
	Page
	Count State[int]
	Rest  Derived[int] `from:"Count % 2"`
}

type KeptA struct {
	Page
	a State[string] `keep:"same"`
}

type KeptB struct {
	Page
	b State[string] `keep:"same"`
}

type BadPace struct {
	Page
	a State[string] `debounce:"1s"`
}

type BadScope struct {
	Page
	a State[string] `scope:"page" notify:"OnA"`
}

func (p *BadScope) OnA(s string) error { return nil }

// Events that go as HTTP requests, the way a framework's router takes them,
// carry the browser's states and bring the host's writes back as well.
func TestStateOverHTTPEvents(t *testing.T) {
	srv := sigServer(t, sigFS, &SigTabs{}, "/sigtabs", HTTPEvents())
	tb := sigTab(t, srv.URL+"/sigtabs")
	tb.eval(`document.querySelector(".details").click()`)
	tb.wait(`!document.querySelector(".panel").hidden`)
	tb.eval(`document.querySelector(".save").click()`)
	tb.wait(`document.querySelector(".saved").textContent == "details/open" && document.querySelector(".panel").hidden`)
	t.Log(tb.str(`window.__logs`))
	if got := tb.str(`window.__sockets`); !strings.Contains(got, "EventSource") {
		t.Fatalf("the page's events didn't go over HTTP: %s", got)
	}
}

type SigLazyDialog struct {
	Page
	open     State[bool]
	Greeting string
}

func (p *SigLazyDialog) Mount() error { p.Greeting = "hello"; return nil }

var lazyDialogFS = fstest.MapFS{
	"siglazydialog.vuka.html": {Data: []byte(`<main>
  <button class="open" onClick={open = true}>Open</button>
  <components.SigModal show={open} lazy>
    <slot:loading><i class="wait">Loading</i></slot:loading>
    <p class="late">{Greeting}</p>
  </components.SigModal>
</main>`)},
	"components/sig-modal.vuka.html": dialogFS["components/sig-modal.vuka.html"],
}

// A component's lazy attribute holds its content back until its show holds.
func TestStateLazyAttributeOfAComponent(t *testing.T) {
	srv := sigServer(t, lazyDialogFS, &SigLazyDialog{}, "/siglazydialog", Components(&SigModal{}))
	if got := getPage(t, srv.URL+"/siglazydialog"); strings.Contains(got, `class="late"`) {
		t.Fatalf("the content rendered with the page:\n%s", got)
	}
	tb := sigTab(t, srv.URL+"/siglazydialog")
	tb.eval(`document.querySelector(".open").click()`)
	tb.wait(`document.querySelector(".late") && document.querySelector(".late").textContent == "hello" && !document.querySelector(".modal").hidden`)
}

type SigExprPage struct {
	Page
	away State[bool]
}

var exprFS = fstest.MapFS{
	"sigexprpage.vuka.html": {Data: []byte(`<main>
  <button class="away" onClick={away = !away}>away</button>
  <components.SigView show={!away}><p>here</p></components.SigView>
</main>`)},
	"components/sig-view.vuka.html": {Data: []byte(`<div class="modal" show={Show}>{children}</div>`)},
}

type SigView struct {
	Component
	Show State[bool]
}

// A state passed as an expression of states: the child follows it.
func TestStatePassedAsAnExpression(t *testing.T) {
	srv := sigServer(t, exprFS, &SigExprPage{}, "/sigexprpage", Components(&SigView{}))
	tb := sigTab(t, srv.URL+"/sigexprpage")
	if tb.str(`document.querySelector(".modal").hidden`) != "false" {
		t.Fatal("the child doesn't show while the expression holds")
	}
	tb.eval(`document.querySelector(".away").click()`)
	tb.wait(`document.querySelector(".modal").hidden`)
}
