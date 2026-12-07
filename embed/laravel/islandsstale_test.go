package vukalaravel

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/processtest"
)

// listenOrigin is the origin of a server that answers until the test ends.
func listenOrigin(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return "http://" + l.Addr().String() + "/"
}

// closedOrigin is the origin of a server that has gone.
func closedOrigin(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + l.Addr().String() + "/"
	l.Close()
	return origin
}

func devManifest(t *testing.T, pid int, origin string) string {
	t.Helper()
	return fmt.Sprintf(`{"dev":{"pid":%d,"origin":%q},"islands":{"a":{"name":"a","module":"%s@id/__x00__vuka-island:a"}}}`, pid, origin, origin)
}

// deadPID is the pid of a process that has exited.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// A dev server's manifest is followed while the server is alive: its pid
// is running and its origin answers.
func TestDevServing(t *testing.T) {
	live, gone := listenOrigin(t), closedOrigin(t)
	for name, tc := range map[string]struct {
		manifest string
		want     bool
	}{
		"a live server":                  {devManifest(t, os.Getpid(), live), true},
		"its process is gone":            {devManifest(t, deadPID(t), live), false},
		"its origin doesn't answer":      {devManifest(t, os.Getpid(), gone), false},
		"a manifest from before the pid": {fmt.Sprintf(`{"islands":{"a":{"module":"%s@id/x"}}}`, live), true},
		"such a manifest, server gone":   {fmt.Sprintf(`{"islands":{"a":{"module":"%s@id/x"}}}`, gone), false},
		"a build's manifest":             {`{"islands":{"a":{"name":"a","module":"i/a-1.js"}}}`, false},
		"a build without islands":        {`{"islands":{}}`, false},
		"not JSON":                       {`{`, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "manifest.json"), tc.manifest)
			if got := devServing(dir); got != tc.want {
				t.Fatalf("devServing = %v", got)
			}
		})
	}
	if devServing(t.TempDir()) {
		t.Fatal("a directory with no manifest is served")
	}
}

const wiredConfig = "import vukaIslands from './vite/vuka-islands.mjs'\nexport default { plugins: [vukaIslands()] }\n"

// With the plugin in the app's own Vite config, the separate islands config
// an earlier install wrote is left unrun, by vuka:islands and vuka:build.
func TestSeparateConfigIsIgnoredWhenTheMainConfigHasThePlugin(t *testing.T) {
	for _, command := range []string{"vuka:islands", "vuka:build"} {
		t.Run(command, func(t *testing.T) {
			client, base := commandApp(t, boardFS)
			writeFile(t, filepath.Join(base, "vite.config.ts"), wiredConfig)
			touch(t, filepath.Join(base, islandsConfig))
			touch(t, filepath.Join(base, "node_modules", ".bin", "vite"))
			processes := processtest.New(client).PreventStrayProcesses()

			client.Command(command).AssertSuccessful().AssertErrorOutputContains("obsolete")
			processes.AssertNothingRan()
		})
	}
}

// Without the plugin in the main config the separate one is built, as ever.
func TestSeparateConfigRunsWithoutThePluginInTheMainConfig(t *testing.T) {
	client, base := commandApp(t, boardFS)
	writeFile(t, filepath.Join(base, "vite.config.ts"), "export default { plugins: [] }\n")
	touch(t, filepath.Join(base, islandsConfig))
	touch(t, filepath.Join(base, "node_modules", ".bin", "vite"))
	processes := processtest.New(client).PreventStrayProcesses().Respond("*", processtest.Result{})

	client.Command("vuka:islands").AssertSuccessful()
	processes.AssertRanWhere(ranVite(filepath.Join(base, "node_modules", ".bin", "vite"), "build", "-c", islandsConfig))
}

// An install that wires the app's config says the separate one is
// obsolete; --force removes it only when it is the starter install wrote.
func TestInstallRetiresTheSeparateConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		force   bool
		removed bool
		say     string
	}{
		"left without force":  {fmt.Sprintf(starterConfig, "react", "@vitejs/plugin-react"), false, false, "`--force` removes it"},
		"removed with force":  {fmt.Sprintf(starterConfig, "react", "@vitejs/plugin-react"), true, true, "Removed the obsolete"},
		"vue starter":         {fmt.Sprintf(starterConfig, "vue", "@vitejs/plugin-vue"), true, true, "Removed the obsolete"},
		"CRLF starter":        {strings.ReplaceAll(fmt.Sprintf(starterConfig, "react", "@vitejs/plugin-react"), "\n", "\r\n"), true, true, "Removed the obsolete"},
		"edited, even forced": {"export default { plugins: [mine()] }\n", true, false, "isn't the starter"},
	} {
		t.Run(name, func(t *testing.T) {
			client, base := commandApp(t, boardFS)
			writeFile(t, filepath.Join(base, "vite.config.ts"), "export default { plugins: [] }\n")
			writeFile(t, filepath.Join(base, islandsConfig), tc.content)
			cmd := "vuka:install"
			if tc.force {
				cmd += " --force"
			}
			client.Command(cmd).AssertSuccessful().AssertErrorOutputContains(tc.say)
			_, err := os.Stat(filepath.Join(base, islandsConfig))
			if removed := err != nil; removed != tc.removed {
				t.Fatalf("removed = %v", removed)
			}
		})
	}
}

// A separate config that stays the app's islands build (--separate, or a
// main config with no plugins list) isn't called obsolete.
func TestInstallKeepsASeparateConfigThatIsInUse(t *testing.T) {
	client, base := commandApp(t, boardFS)
	writeFile(t, filepath.Join(base, "vite.config.ts"), "export default {}\n")
	writeFile(t, filepath.Join(base, islandsConfig), "export default {}\n")
	client.Command("vuka:install --force").AssertSuccessful().AssertErrorOutputMissing("obsolete")
	if _, err := os.Stat(filepath.Join(base, islandsConfig)); err != nil {
		t.Fatal("a separate config in use was removed")
	}
}
