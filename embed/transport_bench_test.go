package vuka

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// One click of the counter, from the browser's side of the wire: the event
// sent, the patch read back. Over the live socket (the default), and over
// HTTP (HTTPEvents: each event a POST through the program's router, its
// reply down the event stream), which is the framework package's default.
// The page's engine work is the same; this is what the transport adds.
func BenchmarkParityTransport(b *testing.B) {
	for _, mode := range []string{"socket", "http"} {
		b.Run(mode, func(b *testing.B) {
			noVerify(b)
			opts := []Option{Pages(parityFS)}
			if mode == "http" {
				opts = append(opts, HTTPEvents())
			}
			app, err := New(opts...)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { app.Close(context.Background()) })
			mux := http.NewServeMux()
			mux.Handle("/counter", app.Page(&ParityCounter{}, Route("/counter")))
			mux.Handle("/_vuka/", app.Runtime())
			srv := httptest.NewServer(mux)
			b.Cleanup(srv.Close)
			jar, _ := cookiejar.New(nil)
			client := &http.Client{Jar: jar}
			res, err := client.Get(srv.URL + "/counter")
			if err != nil {
				b.Fatal(err)
			}
			page, _ := io.ReadAll(res.Body)
			res.Body.Close()
			i := strings.Index(string(page), `data-vk-token="`)
			if i < 0 {
				i = strings.Index(string(page), `data-vk-join="`)
			}
			if i < 0 {
				b.Fatalf("no token:\n%s", page)
			}
			rest := string(page[i:])
			rest = rest[strings.Index(rest, `="`)+2:]
			token := rest[:strings.Index(rest, `"`)]
			event := []byte(`{"type":"event","ref":2,"target":"c1:Inc","event":"click"}`)
			ctx := context.Background()
			if mode == "socket" {
				ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+url.QueryEscape(token), nil)
				if err != nil {
					b.Fatal(err)
				}
				b.Cleanup(func() { ws.CloseNow() })
				ws.SetReadLimit(1 << 24)
				ws.Write(ctx, websocket.MessageText, []byte(`{"type":"join","ref":1,"v":2}`))
				if _, _, err := ws.Read(ctx); err != nil {
					b.Fatal(err)
				}
				b.ResetTimer()
				for b.Loop() {
					ws.Write(ctx, websocket.MessageText, event)
					if _, _, err := ws.Read(ctx); err != nil {
						b.Fatal(err)
					}
				}
				return
			}
			req, _ := http.NewRequest("GET", srv.URL+"/_vuka/live?transport=sse&t="+url.QueryEscape(token), nil)
			req.Header.Set("Accept", "text/event-stream")
			sres, err := client.Do(req)
			if err != nil || sres.StatusCode != 200 {
				b.Fatalf("stream: %v %v", sres, err)
			}
			b.Cleanup(func() { sres.Body.Close() })
			sc := bufio.NewScanner(sres.Body)
			sc.Buffer(nil, 1<<24)
			next := func() (name, data string) {
				for sc.Scan() {
					switch l := sc.Text(); {
					case l == "" && data != "":
						return
					case strings.HasPrefix(l, "event: "):
						name = strings.TrimPrefix(l, "event: ")
					case strings.HasPrefix(l, "data: "):
						data += strings.TrimPrefix(l, "data: ")
					}
				}
				b.Fatal("the stream ended")
				return
			}
			_, ready := next()
			var r struct{ ID string }
			if json.Unmarshal([]byte(ready), &r) != nil || r.ID == "" {
				b.Fatalf("ready: %s", ready)
			}
			post := func(path string, hdr map[string]string, body []byte) {
				rq, _ := http.NewRequest("POST", srv.URL+path, bytes.NewReader(body))
				for k, v := range hdr {
					rq.Header.Set(k, v)
				}
				rs, err := client.Do(rq)
				if err != nil {
					b.Fatal(err)
				}
				io.Copy(io.Discard, rs.Body)
				rs.Body.Close()
				if rs.StatusCode != http.StatusNoContent {
					b.Fatalf("POST %s: %d", path, rs.StatusCode)
				}
			}
			post("/_vuka/live?c="+r.ID, nil, []byte(`{"type":"join","ref":1,"v":2}`))
			next()
			b.ResetTimer()
			for b.Loop() {
				post("/counter", map[string]string{EventHeaderName: r.ID}, event)
				next()
			}
		})
	}
}

// EventHeaderName is the header an event's POST names its connection by.
const EventHeaderName = "Vk-Event"
