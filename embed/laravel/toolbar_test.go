package vukalaravel

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
)

func TestObserveKeepsTheAppsOwnHooks(t *testing.T) {
	var queries, logs int
	o := Observe(laravel.Options{QueryListener: func(context.Context, db.ExecutedQuery) { queries++ }, LogHandler: func(next slog.Handler, _ *config.Env) (slog.Handler, error) { logs++; return next, nil }})
	o.QueryListener(context.Background(), db.ExecutedQuery{SQL: " select 1 "})
	h, err := o.LogHandler(slog.NewTextHandler(&strings.Builder{}, nil), nil)
	if err != nil || h == nil || queries != 1 || logs != 1 {
		t.Fatalf("queries %d logs %d err %v", queries, logs, err)
	}
}
