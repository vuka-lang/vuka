package vukalaravel

import (
	"context"
	"log/slog"
	"strings"
	"time"

	vukaweb "github.com/vuka-lang/web/v2"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
)

// Observe returns opts with the vuka toolbar fed by Laravel: every query the
// application runs is a row of the SQL panel of the request (or live
// message) whose context ran it, and its logger's records are rows of the
// Logs panel. A context no development toolbar watches costs a nil check.
// A QueryListener or LogHandler already set still runs.
func Observe(opts laravel.Options) laravel.Options {
	opts.QueryListener = chainListener(opts.QueryListener)
	logs := opts.LogHandler
	opts.LogHandler = func(next slog.Handler, env *config.Env) (slog.Handler, error) {
		if logs != nil {
			var err error
			if next, err = logs(next, env); err != nil {
				return nil, err
			}
		}
		return vukaweb.ToolbarLogs(next), nil
	}
	return opts
}

func chainListener(next db.Listener) db.Listener {
	return func(ctx context.Context, q db.ExecutedQuery) {
		vukaweb.NoteStatement(ctx, vukaweb.Statement{
			SQL:      strings.TrimSpace(q.SQL),
			DB:       q.Connection,
			Start:    time.Now().Add(-q.Duration),
			Duration: q.Duration,
			Rows:     -1,
		})
		if next != nil {
			next(ctx, q)
		}
	}
}
