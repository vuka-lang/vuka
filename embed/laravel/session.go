package vukalaravel

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/vuka-lang/vuka/embed/v2"
	"go.laravel.com/session"
	"go.laravel.com/web"
)

// keyPrefix is where the engine's values live in the framework's session:
// session.Put("vuka.<name>", …), beside the app's own.
const keyPrefix = "vuka."

type requestKey struct{}

// requestOf is the framework's request the middleware planted on ctx: a
// standard handler's context carries none of its own, so the engine —
// which runs inside one — reads the session through it.
func requestOf(ctx context.Context) *web.Request {
	r, _ := ctx.Value(requestKey{}).(*web.Request)
	if r == nil || !r.HasSession() {
		return nil
	}
	return r
}

// frameworkSession is the engine's session on the framework's (embed.SessionStore).
type frameworkSession struct{}

var _ embed.Sessions = frameworkSession{}

func (frameworkSession) ID(ctx context.Context) string {
	if r := requestOf(ctx); r != nil {
		return r.Session().ID()
	}
	return ""
}

func (frameworkSession) Token(ctx context.Context) string {
	if r := requestOf(ctx); r != nil {
		return r.Session().Token()
	}
	return ""
}

func (frameworkSession) Values(ctx context.Context) map[string]any {
	r := requestOf(ctx)
	if r == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range r.Session().All() {
		if name, ok := strings.CutPrefix(k, keyPrefix); ok {
			out[name] = v
		}
	}
	return out
}

func (frameworkSession) Put(ctx context.Context, set map[string]any, del []string) error {
	r := requestOf(ctx)
	if r == nil {
		return errNoRequest
	}
	s := r.Session()
	for k, v := range set {
		s.Put(keyPrefix+k, v)
	}
	for _, k := range del {
		s.Forget(keyPrefix + k)
	}
	return nil
}

var errNoRequest = errors.New("vukalaravel: the framework's request is gone, so its session can't be written from here")

type flashKey struct{}

type feedbackKey struct{}

// feedback is what the previous request flashed for a form: its
// validation errors by field and the input it was sent.
type feedback struct {
	errs map[string][]string
	old  map[string]any
}

// oldInputKey is where the framework's session keeps old form input.
const oldInputKey = "_old_input"

// takeFeedback is the errors and old input the request arrived with, read
// before the session ages them away: the default bag's errors, or every
// bag's when the default has none.
func takeFeedback(s *session.Session) *feedback {
	fb := &feedback{errs: map[string][]string{}}
	bags := s.ErrorBags()
	names := []string{session.DefaultBag}
	if len(bags[session.DefaultBag]) == 0 {
		names = names[:0]
		for name := range bags {
			names = append(names, name)
		}
		slices.Sort(names)
	}
	for _, name := range names {
		for field, msgs := range bags[name].All() {
			fb.errs[field] = append(fb.errs[field], msgs...)
		}
	}
	if old, ok := s.Value[map[string]any](oldInputKey); ok {
		fb.old = old
	}
	if len(fb.errs) == 0 && len(fb.old) == 0 {
		return nil
	}
	return fb
}

func feedbackRead(ctx context.Context) (map[string][]string, map[string]any) {
	if fb, _ := ctx.Value(feedbackKey{}).(*feedback); fb != nil {
		return fb.errs, fb.old
	}
	return nil, nil
}

// flashLevels are the session keys a page's {messages} read from the
// framework's flash: the conventional "status", and one per level.
var flashLevels = []struct{ key, level string }{
	{"status", "info"}, {"info", "info"}, {"success", "success"}, {"warning", "warning"}, {"error", "error"},
}

// takeFlash is the flash the request arrived with, read before the session
// ages it away.
func takeFlash(s *session.Session) []embed.FlashMessage {
	var out []embed.FlashMessage
	for _, f := range flashLevels {
		if v, ok := s.Value[string](f.key); ok && v != "" {
			out = append(out, embed.FlashMessage{Level: f.level, Text: v})
		}
	}
	return out
}

func flashRead(ctx context.Context) []embed.FlashMessage {
	m, _ := ctx.Value(flashKey{}).([]embed.FlashMessage)
	return m
}

// flashWrite flashes into the framework's session, for the page the event
// navigates to.
func flashWrite(ctx context.Context, level, text string) {
	if r := requestOf(ctx); r != nil {
		r.Session().Flash(level, text)
	}
}

// plant puts the request on the context for the engine's session, and
// after the request ends the pages of a session it destroyed: a sign-out
// (auth.Logout invalidates the session), a sign-in (it regenerates it), and
// the user's other sessions when a password changes
// (auth.UpdatePassword), so no stale tab keeps running.
type plant[U any] struct{ p *Package[U] }

func (m plant[U]) Handle(r *web.Request, next web.Next) *web.Response {
	ctx := context.WithValue(r.Context(), requestKey{}, r)
	if r.HasSession() {
		ctx = context.WithValue(ctx, flashKey{}, takeFlash(r.Session()))
		if fb := takeFeedback(r.Session()); fb != nil {
			ctx = context.WithValue(ctx, feedbackKey{}, fb)
		}
	}
	res := next(r.WithContext(ctx))
	if !r.HasSession() || m.p.app == nil {
		return res
	}
	s := r.Session()
	for _, id := range s.Destroyed() {
		m.p.app.CloseSession(id)
	}
	if uid := s.OthersDestroyed(); uid != "" {
		keep := s.ID()
		m.p.app.CloseUsers(func(ctx context.Context, _ *embed.User) bool {
			pr := requestOf(ctx)
			if pr == nil || pr.Session().ID() == keep {
				return false
			}
			id, _ := pr.Session().Value[string](session.UserIDKey)
			return id == uid
		})
	}
	return res
}
