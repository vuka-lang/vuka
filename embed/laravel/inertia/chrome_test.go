package vukainertia_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

// chrome is a headless Chrome driven over the DevTools protocol through a
// pipe (--remote-debugging-pipe). Tests skip without Chrome; VUKA_CHROME
// names the binary.
type chrome struct {
	t   *testing.T
	in  *os.File
	out *bufio.Reader
	id  int
}

func chromeBinary() string {
	if b := os.Getenv("VUKA_CHROME"); b != "" {
		return b
	}
	for _, b := range []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Chromium.app/Contents/MacOS/Chromium"} {
		if _, err := os.Stat(b); err == nil {
			return b
		}
	}
	for _, b := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(b); err == nil {
			return p
		}
	}
	return ""
}

func launchChrome(t *testing.T) *chrome {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Chrome is driven through fds 3 and 4, which Windows doesn't pass on")
	}
	bin := chromeBinary()
	if bin == "" {
		t.Skip("no Chrome (set VUKA_CHROME)")
	}
	cmdR, cmdW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	resR, resW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--headless=new", "--remote-debugging-pipe", "--user-data-dir="+t.TempDir(),
		"--no-first-run", "--no-default-browser-check", "--disable-gpu", "--disable-extensions",
		"--password-store=basic", "--use-mock-keychain", "about:blank")
	cmd.ExtraFiles = []*os.File{cmdR, resW}
	if err := cmd.Start(); err != nil {
		t.Skipf("starting Chrome: %v", err)
	}
	cmdR.Close()
	resW.Close()
	c := &chrome{t: t, in: cmdW, out: bufio.NewReader(resR)}
	t.Cleanup(func() {
		c.in.Close()
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			<-done
		}
	})
	return c
}

// call sends a command (to a page's session when session isn't empty) and
// returns its result, skipping the events that come before it.
func (c *chrome) call(session, method string, params, result any) error {
	c.id++
	msg := map[string]any{"id": c.id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	if session != "" {
		msg["sessionId"] = session
	}
	b, _ := json.Marshal(msg)
	if _, err := c.in.Write(append(b, 0)); err != nil {
		return err
	}
	for {
		raw, err := c.out.ReadBytes(0)
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		var m struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw[:len(raw)-1], &m) != nil || m.ID != c.id {
			continue
		}
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if result != nil {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	}
}

// tab is a page of the browser.
type tab struct {
	c       *chrome
	session string
}

// logs records what a page logs with console.warn and console.error and its
// uncaught errors, in window.__logs, and the sockets it opens, in
// window.__sockets (the live runtime's connection is one or the other).
const logs = `window.__logs = []; window.__sockets = [];
for (const level of ["warn", "error"]) {
	const f = console[level];
	console[level] = (...a) => { window.__logs.push(level + ": " + a.map(String).join(" ")); f.apply(console, a) };
}
addEventListener("error", (e) => window.__logs.push("uncaught " + e.message));
addEventListener("unhandledrejection", (e) => window.__logs.push("unhandled rejection " + e.reason));
for (const name of ["WebSocket", "EventSource"]) {
	const Base = window[name];
	window[name] = class extends Base { constructor(...a) { super(...a); window.__sockets.push(name + " " + a[0]) } };
}`

func (c *chrome) open(t *testing.T) *tab {
	t.Helper()
	var target struct{ TargetID string }
	if err := c.call("", "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		c.t.Fatal(err)
	}
	var att struct{ SessionID string }
	if err := c.call("", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &att); err != nil {
		c.t.Fatal(err)
	}
	p := &tab{c, att.SessionID}
	// the page's connections close before the test's server does
	t.Cleanup(func() { c.call("", "Target.closeTarget", map[string]any{"targetId": target.TargetID}, nil) })
	p.do("Page.enable", nil)
	p.do("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": logs})
	return p
}

func (p *tab) do(method string, params any) {
	p.c.t.Helper()
	if err := p.c.call(p.session, method, params, nil); err != nil {
		p.c.t.Fatal(err)
	}
}

// goTo starts loading url and returns without waiting for the document.
func (p *tab) goTo(url string) {
	p.c.t.Helper()
	p.do("Page.navigate", map[string]any{"url": url})
}

// eval is the value of a JavaScript expression (awaited when a promise).
func (p *tab) eval(expr string) (any, error) {
	var r struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := p.c.call(p.session, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true}, &r); err != nil {
		return nil, err
	}
	if r.ExceptionDetails != nil {
		return nil, fmt.Errorf("%s: %s %s", expr, r.ExceptionDetails.Text, r.ExceptionDetails.Exception.Description)
	}
	return r.Result.Value, nil
}

// str is a JavaScript expression's value as a string, "" when it fails.
func (p *tab) str(expr string) string {
	v, _ := p.eval(`String(` + expr + `)`)
	s, _ := v.(string)
	return s
}

// wait polls a JavaScript condition for up to 10 seconds; an evaluation
// that fails (a navigation destroyed the context) means "not yet".
func (p *tab) wait(cond string) {
	p.c.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if v, err := p.eval("!!(" + cond + ")"); err == nil && v == true {
			return
		}
		if time.Now().After(deadline) {
			p.c.t.Fatalf("timed out waiting for %s on %s\nlogs: %s", cond, p.str("location.href"), p.str("window.__logs"))
		}
		time.Sleep(25 * time.Millisecond)
	}
}
