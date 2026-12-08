package vuka

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
)

type Gallery struct {
	Page
	Avatar Upload `accept:"image/*,.png" max:"1KB" entries:"2"`
	Notes  Upload
	Got    string
}

func (g *Gallery) Save(ctx context.Context) error {
	var names []string
	for _, f := range g.Avatar.Entries() {
		r, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return err
		}
		names = append(names, fmt.Sprintf("%s:%d:%s:%s", f.Name, f.Size, f.Type, b))
	}
	g.Got = strings.Join(names, "|")
	return nil
}

func (g *Gallery) Fail(ctx context.Context) error {
	for _, f := range g.Avatar.Entries() {
		r, _ := f.Open()
		io.Copy(io.Discard, r)
	}
	return errors.New("no")
}

var galleryFS = fstest.MapFS{"gallery.vuka.html": {Data: []byte(`<main>
  <p class="got">got:{Got}</p>
  <input type="file" upload={Avatar}/>
  <p class="busy">{Avatar.busy}</p>
  <button class="save" onClick={Save()}>save</button>
  <button class="fail" onClick={Fail()}>fail</button>
</main>`)}}

var joinTicketRE = regexp.MustCompile(`_vk_upload\.Avatar\\" value=\\"([^\\]+)\\"`)

var ticketRE = regexp.MustCompile(`name="_vk_upload\.Avatar" value="([^"]+)"`)

func sendFile(t *testing.T, base, ticket, name string, body []byte) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", base+"/_vuka/upload", bytes.NewReader(body))
	req.Header.Set("Vk-Upload", ticket)
	req.Header.Set("Vk-Upload-Name", name)
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// A file goes up to the engine on its own, and the event that reads it
// consumes it; one that fails keeps it.
func TestUploadIsReadByTheEventAndConsumed(t *testing.T) {
	srv, c := formPage(t, galleryFS, "/gallery", &Gallery{})
	page := get(t, c, srv.URL+"/gallery")
	m := ticketRE.FindStringSubmatch(page)
	if m == nil || !strings.Contains(page, `type="file"`) || !strings.Contains(page, "<progress") {
		t.Fatalf("the upload control isn't rendered:\n%s", page)
	}
	ticket := m[1]

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, page), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	joined, _ := json.Marshal(read(t, ctx, ws))
	if m := joinTicketRE.FindSubmatch(joined); m != nil {
		ticket = string(m[1]) // the live instance's, as the runtime reads it off the joined page
	} else {
		t.Fatalf("no ticket in the joined page: %s", joined)
	}
	if status, out := sendFile(t, srv.URL, ticket, "a.png", bytes.Repeat([]byte("x"), 2000)); status != 413 {
		t.Fatalf("a file over max: %d %v", status, out)
	}
	if status, out := sendFile(t, srv.URL, ticket, "a.pdf", []byte("%PDF-1.4 hi")); status != 415 {
		t.Fatalf("a file accept refuses: %d %v", status, out)
	}
	if status, out := sendFile(t, srv.URL, ticket, "a.png", []byte("one")); status != 200 {
		t.Fatalf("a good file: %d %v", status, out)
	}
	if status, out := sendFile(t, srv.URL, ticket, "b.png", []byte("two")); status != 200 {
		t.Fatalf("the second file: %d %v", status, out)
	}
	if status, out := sendFile(t, srv.URL, ticket, "c.png", []byte("three")); status != 409 {
		t.Fatalf("a third file in a field of two: %d %v", status, out)
	}

	click := func(ref int, class string) string {
		send(t, ctx, ws, map[string]any{"type": "event", "ref": ref, "event": "click", "target": jsTarget(t, page, class)})
		var out strings.Builder
		for i := 0; i < 6; i++ {
			b, _ := json.Marshal(read(t, ctx, ws))
			out.Write(b)
			if strings.Contains(out.String(), fmt.Sprintf(`"ref":%d`, ref)) {
				break
			}
		}
		return out.String()
	}
	if got := click(2, "fail"); strings.Contains(got, "a.png") {
		t.Fatalf("a failed event: %s", got)
	}
	got := click(3, "save")
	if !strings.Contains(got, "a.png:3:text/plain; charset=utf-8:one|b.png:3:text/plain; charset=utf-8:two") {
		t.Fatalf("the event read the files: %s", got)
	}
	if got := click(4, "save"); strings.Contains(got, "b.png") {
		t.Fatalf("a consumed file is gone: %s", got)
	}
}

// jsTarget is the handler id of the click of the element of class.
func jsTarget(t *testing.T, page, class string) string {
	t.Helper()
	return attrOf(t, page, `class="`+class+`"`, "data-vk-on-click")
}

// Picker is a live component with an upload field of its own.
type Picker struct {
	Component
	Label  string
	avatar Upload `accept:"text/plain" entries:"1"`
	got    string
}

func (p *Picker) Take(ctx context.Context) error {
	f, ok := p.avatar.First()
	if !ok {
		p.got = "none"
		return nil
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	b, _ := io.ReadAll(r)
	r.Close()
	p.got = f.Name + "=" + string(b)
	return nil
}

type PickerHome struct{ Component }

var pickerFS = fstest.MapFS{
	"pickerhome.vuka.html":        {Data: []byte(`<main><components.Picker label="p"/></main>`)},
	"components/picker.vuka.html": {Data: []byte(`<section><input type="file" upload={avatar}/><p class="got">{got}</p><button class="take" onClick={Take()}>take</button></section>`)},
}

func TestUploadInALiveComponent(t *testing.T) {
	app, err := New(Pages(pickerFS), Components(&Picker{}), Dev())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/", app.Page(&PickerHome{}, Route("/")))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := srv.Client()
	page := get(t, c, srv.URL+"/")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, page), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	var joined strings.Builder
	for i := 0; i < 4 && !strings.Contains(joined.String(), "_vk_upload"); i++ {
		b, _ := json.Marshal(read(t, ctx, ws))
		joined.Write(b)
	}
	m := regexp.MustCompile(`_vk_upload\.avatar\\" value=\\"([^\\]+)\\"`).FindStringSubmatch(joined.String())
	if m == nil {
		t.Fatalf("no ticket in the joined page: %s", joined.String())
	}
	if status, out := sendFile(t, srv.URL, m[1], "n.txt", []byte("hello")); status != 200 {
		t.Fatalf("upload to a component's field: %d %v", status, out)
	}
	target := regexp.MustCompile(`data-vk-on-click=\\"([^\\]+:Take)\\"`).FindStringSubmatch(joined.String())
	if target == nil {
		t.Fatalf("no Take handler: %s", joined.String())
	}
	send(t, ctx, ws, map[string]any{"type": "event", "ref": 2, "event": "click", "target": target[1]})
	var got strings.Builder
	for i := 0; i < 6 && !strings.Contains(got.String(), `"ref":2`); i++ {
		b, _ := json.Marshal(read(t, ctx, ws))
		got.Write(b)
	}
	if !strings.Contains(got.String(), "n.txt=hello") {
		t.Fatalf("the component's event read its file: %s", got.String())
	}
}
