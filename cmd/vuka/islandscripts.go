package main

import (
	"regexp"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// browserScript is the <script lang="ts"> of a host template component.
type browserScript struct {
	scope string // the component's id, which its root carries (data-vk-s)
	src   string
	line  int // its first line in the file, 1-based
}

var (
	scriptTagOpen = regexp.MustCompile(`(?i)<script\b([^>]*)>`)
	scriptLang    = regexp.MustCompile(`(?i)(?:^|\s)lang\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	scriptClose   = regexp.MustCompile(`(?i)</script\s*>`)
)

// extractBrowserScript is the <script lang="ts"> of the template file
// name, nil when it has none; the scope is transpile.HostScopeID's.
func extractBrowserScript(name string, src []byte) *browserScript {
	for off := 0; ; {
		m := scriptTagOpen.FindSubmatchIndex(src[off:])
		if m == nil {
			return nil
		}
		body := off + m[1]
		end := scriptClose.FindIndex(src[body:])
		if end == nil {
			return nil
		}
		lang := ""
		if l := scriptLang.FindStringSubmatch(string(src[off+m[2] : off+m[3]])); l != nil {
			lang = strings.ToLower(strings.TrimSpace(l[1] + l[2] + l[3]))
		}
		if lang == "ts" {
			return &browserScript{scope: strings.ToLower(transpile.HostComponentName(name)), src: string(src[body : body+end[0]]), line: 1 + strings.Count(string(src[:body]), "\n")}
		}
		off = body + end[1]
	}
}
