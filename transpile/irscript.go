package transpile

import "strings"

// HostScopeID is the id a template component's script is found by: the
// component's name, lower-case, as the build's modules are named.
func HostScopeID(name string) string { return strings.ToLower(HostComponentName(name)) }
