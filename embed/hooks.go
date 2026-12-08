package vuka

import (
	"context"
	"reflect"

	"github.com/vuka-lang/ui/v2/live/host"
)

// A call's result is built from the instance's state and the base
// recordings (flash, session), then handed to the hooks, which add what
// their own feature recorded on the call: pushes, tracking, signal
// writes. A feature registers its hooks from an init in its own file, so
// none edits the bridge. Hooks run in registration order, which is file
// order; one that needs another's output belongs in the same file.

// stateResultHook adds to the result of an event, Info, Update, Change,
// Load or any other call that returns state.
type stateResultHook func(ctx context.Context, b *bridge, s *pageSchema, cc *callState, res *host.StateResult) error

// mountResultHook adds to the result of a mount.
type mountResultHook func(ctx context.Context, b *bridge, s *pageSchema, cc *callState, res *host.MountResult) error

// mountInitHook runs on a new instance before its Mount method: a kind
// that sets the values an instance starts with.
type mountInitHook func(ctx context.Context, b *bridge, s *pageSchema, pv reflect.Value) error

// instanceHook runs on every instance a call builds, before the method it
// calls: what a call carries beyond the state (an event's uploads).
type instanceHook func(ctx context.Context, b *bridge, s *pageSchema, pv reflect.Value, cc *callState)

var (
	instanceHooks    []instanceHook
	stateResultHooks []stateResultHook
	mountResultHooks []mountResultHook
	mountInitHooks   []mountInitHook
)

func onStateResult(h stateResultHook) { stateResultHooks = append(stateResultHooks, h) }
func onInstance(h instanceHook)       { instanceHooks = append(instanceHooks, h) }
func onMountInit(h mountInitHook)     { mountInitHooks = append(mountInitHooks, h) }
func onMountResult(h mountResultHook) { mountResultHooks = append(mountResultHooks, h) }
