package embed

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
)

// Under Dev a page that imports a package nothing registered yet (a new
// import in a script) can't run until the program is rebuilt with the
// registry that holds it. The app writes the generated registry
// (vuka_imports_gen.go, in the package that declares the app) so the
// program's own watcher rebuilds, and says so to the pages open in the
// browser: a notice, not an error, which clears when the new process is
// up and the pages reload.

// notice is the dev notice the open pages poll.
type notice struct{ Text string }

// declaredAt records the Go file that declares the app: the first caller
// outside the embed packages, where the registry goes beside.
func (a *App) declaredAt() {
	pcs := make([]uintptr, 16)
	n := runtime.Callers(3, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if !strings.HasPrefix(f.Function, "github.com/vuka-lang/vuka/embed/") && strings.HasSuffix(f.File, ".go") && !strings.HasSuffix(f.File, "_test.go") &&
			!strings.Contains(filepath.ToSlash(f.File), "/pkg/mod/") && !strings.HasPrefix(f.File, runtime.GOROOT()) {
			a.appFile = f.File
			return
		}
		if !more {
			return
		}
	}
}

// syncRegistry rewrites the generated registry when the markup calls what it
// doesn't hold, and raises the rebuild notice. Only under Dev, and only
// with the program's source at hand.
func (a *App) syncRegistry(trees []*tree, mb []byte) {
	if !a.cfg.dev || a.appFile == "" {
		return
	}
	var missing []string
	imports.RLock()
	for _, n := range calledImports(mb) {
		if _, ok := imports.m[n]; !ok {
			missing = append(missing, n)
		}
	}
	imports.RUnlock()
	if len(missing) == 0 {
		return
	}
	root := moduleRoot(&a.cfg)
	if root == "" {
		return
	}
	if rel, err := filepath.Rel(root, a.appFile); err != nil || strings.HasPrefix(rel, "..") {
		return // the app's file isn't in the module the pages are in
	}
	var col embedimports.Collector
	for _, t := range trees {
		for _, p := range sortedSrc(t) {
			col.Add(p, t.src[p])
		}
	}
	paths := map[string]bool{}
	var pkgs []string
	for _, im := range col.Imports() {
		pkgs = append(pkgs, im.Path)
	}
	set, err := embedimports.Load(root, pkgs...)
	if err != nil {
		a.logf("embed: Dev: can't load the packages the pages import: %v", err)
		return
	}
	f, err := parser.ParseFile(token.NewFileSet(), a.appFile, nil, parser.PackageClauseOnly)
	if err != nil {
		return
	}
	src, err := embedimports.Generate(set, f.Name.Name, col.Imports())
	if err != nil {
		a.logf("embed: Dev: %v", err)
		return
	}
	target := filepath.Join(filepath.Dir(a.appFile), embedimports.FileName)
	if have, _ := os.ReadFile(target); bytes.Equal(have, src) {
		return // written already: the rebuild is on its way
	}
	if err := os.WriteFile(target, src, 0o644); err != nil {
		a.logf("embed: Dev: %v", err)
		return
	}
	for _, m := range missing {
		paths[m[:strings.LastIndexByte(m, '.')]] = true
	}
	var names []string
	for p := range paths {
		names = append(names, p)
	}
	sort.Strings(names)
	text := fmt.Sprintf("rebuilding: %s imported", strings.Join(names, ", "))
	a.notice.Store(&notice{Text: text})
	a.logf("embed: Dev: %s; wrote %s", text, target)
}

func sortedSrc(t *tree) []string {
	out := make([]string, 0, len(t.src))
	for p := range t.src {
		if strings.HasSuffix(p, ext) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// devStatus answers the status the notice script polls.
func (a *App) devStatus(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	out := map[string]string{}
	if n := a.notice.Load(); n != nil {
		out["notice"] = n.Text
	}
	json.NewEncoder(w).Encode(out)
}

// devNoticeScript polls the status beside the live socket's script and shows
// a notice while the program rebuilds; when it ends, the page reloads.
const devNoticeScript = `<script data-vk-dev-notice>(()=>{const s=document.querySelector('script[src*="live.js"]');if(!s)return;` +
	`const u=new URL(s.getAttribute('src'),location.href).pathname.replace(/live\.js$/,'dev-status');let el=null,seen=false;` +
	`setInterval(async()=>{try{const j=await(await fetch(u,{cache:'no-store'})).json();` +
	`if(j.notice){seen=true;if(!el){el=document.createElement('div');el.setAttribute('role','status');` +
	`el.style.cssText='position:fixed;left:50%;bottom:12px;transform:translateX(-50%);z-index:2147483647;background:#1f2937;color:#e5e7eb;font:13px ui-monospace,monospace;padding:6px 12px;border-radius:6px';document.body.appendChild(el)}el.textContent=j.notice}` +
	`else if(seen){location.reload()}}catch(e){}},700)})()</script>`

// withNotice wraps w so an HTML page written through it carries the notice
// script, under Dev: the browser asks for no compression, so the page can
// be read as it passes.
func (a *App) withNotice(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, *http.Request) {
	if !a.cfg.dev || r.Method != http.MethodGet {
		return w, r
	}
	r = r.Clone(r.Context())
	r.Header.Del("Accept-Encoding")
	return &noticeWriter{ResponseWriter: w}, r
}

type noticeWriter struct {
	http.ResponseWriter
	html bool
	done bool
}

func (n *noticeWriter) WriteHeader(code int) {
	n.html = strings.HasPrefix(n.Header().Get("Content-Type"), "text/html")
	if n.html {
		n.Header().Del("Content-Length")
	}
	n.ResponseWriter.WriteHeader(code)
}

func (n *noticeWriter) Write(b []byte) (int, error) {
	if !n.html && !n.done && n.Header().Get("Content-Type") == "" {
		n.html = strings.HasPrefix(http.DetectContentType(b), "text/html")
	}
	if n.html && !n.done {
		if i := bytes.LastIndex(b, []byte("</body>")); i >= 0 && bytes.Contains(bytes.ToLower(b[:i]), []byte("<html")) {
			n.done = true
			out := append(append(append([]byte{}, b[:i]...), devNoticeScript...), b[i:]...)
			if _, err := n.ResponseWriter.Write(out); err != nil {
				return 0, err
			}
			return len(b), nil
		}
	}
	return n.ResponseWriter.Write(b)
}

func (n *noticeWriter) Flush() {
	if f, ok := n.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
