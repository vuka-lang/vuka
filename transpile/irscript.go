package transpile

import (
	"regexp"
	"strings"
)

// BrowserScript is the browser script of a host template component: the
// <script lang="ts"> below its markup's start, bundled by the build and
// run in the browser once per instance (docs/ui/scripts.md).
type BrowserScript struct {
	Scope string // the component's id, which its root carries (data-vk-s)
	Src   string // the script's TypeScript
	Line  int    // its first line in the file, 1-based
}

// HostScopeID is the id a template component's script is found by: the
// component's name, lower-case, as the build's modules are named.
func HostScopeID(name string) string { return strings.ToLower(HostComponentName(name)) }

var scriptTagOpen = regexp.MustCompile(`(?i)<script\b([^>]*)>`)

// ExtractBrowserScript is the <script lang="ts"> of the template file name,
// nil when it has none. The file's first element, a host's code, is never
// one.
func ExtractBrowserScript(name string, src []byte) *BrowserScript {
	for off := 0; ; {
		m := scriptTagOpen.FindSubmatchIndex(src[off:])
		if m == nil {
			return nil
		}
		body := off + m[1]
		end := scriptEnd(src, body)
		if end < 0 {
			return nil
		}
		lang := scriptLangOf(string(src[off+m[2] : off+m[3]]))
		close := strings.LastIndex(string(src[body:end]), "</")
		if lang == "ts" && close >= 0 {
			return &BrowserScript{Scope: HostScopeID(name), Src: string(src[body : body+close]), Line: 1 + strings.Count(string(src[:body]), "\n")}
		}
		off = end
	}
}
