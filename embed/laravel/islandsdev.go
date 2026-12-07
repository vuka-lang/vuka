package vukalaravel

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// devServing reports whether a Vite dev server is serving the islands whose
// manifest is in dir. The plugin writes the server's pid and origin into
// the manifest and removes it on exit, so a manifest a killed server left
// behind (or one from before the plugin wrote them, or a build's own) is
// followed only while its origin answers.
func devServing(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return false
	}
	var m struct {
		Dev struct {
			PID    int    `json:"pid"`
			Origin string `json:"origin"`
		} `json:"dev"`
		Islands map[string]struct {
			Module string `json:"module"`
		} `json:"islands"`
	}
	if json.Unmarshal(data, &m) != nil {
		return false
	}
	origin := m.Dev.Origin
	if origin == "" {
		for _, is := range m.Islands {
			origin = is.Module
			break
		}
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || (m.Dev.PID > 0 && !alive(m.Dev.PID)) {
		return false
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), map[string]string{"http": "80", "https": "443"}[u.Scheme])
	}
	conn, err := net.DialTimeout("tcp", host, 500*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
