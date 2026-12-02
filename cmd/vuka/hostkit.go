package main

import (
	"fmt"
	"os"

	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host build's <ui.…> tags compile against the ui kit's schema: the one
// the ui module this command links generates from the kit's Go types
// (live/host/kitschema.json), so the props the compiler checks are the
// ones the engine built from the same module renders. vuka ir -kit prints
// it, for tools (an SDK, an editor) that want the kit's props.
func init() {
	k, err := hostir.DecodeKitSchema(host.KitSchema())
	if err != nil {
		fmt.Fprintln(os.Stderr, "vuka: the ui kit's schema doesn't read; <ui.…> tags in host templates compile as template components:", err)
		return
	}
	transpile.HostKit = k
}
