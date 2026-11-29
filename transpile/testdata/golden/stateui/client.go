package stateui

import (
	"reflect"
	"runtime"
	"strings"
)

// Client marks a client component (@ui.Client): the compiler reads it.
type Client struct{}

// Helpers are the registered helpers' twins, by name.
var Helpers = map[string]string{}

// RegisterHelper registers a client component's helper and its twin.
func RegisterHelper(fn any, js ...string) bool {
	Helpers[runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name()] = strings.Join(js, "")
	return true
}
