//go:build unix

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeGo writes an executable go whose body is script, with $REALGO the
// real go of the tests.
func fakeGo(t *testing.T, script string) (path string) {
	t.Helper()
	_, gobin := realGoDir(t)
	path = filepath.Join(t.TempDir(), "go")
	writeFile(t, path, "#!/bin/sh\nREALGO="+gobin+"\n"+script)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// waitFor polls cond until it holds or d passes.
func pollUntil(d time.Duration, cond func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

func pidsIn(t *testing.T, file string) []int {
	t.Helper()
	b, _ := os.ReadFile(file)
	var pids []int
	for _, f := range strings.Fields(string(b)) {
		if n, err := strconv.Atoi(f); err == nil {
			pids = append(pids, n)
		}
	}
	return pids
}

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// go run of a package of another module, in a module requiring vuka, is the
// real go's: it is not the app, so vuka loads and transpiles nothing for it.
func TestGoShimRunOfAnotherModuleIsTheRealGo(t *testing.T) {
	app, _, _ := shimFixtures(t)
	shimDir, entry := selfShim(t)
	record := filepath.Join(t.TempDir(), "args")
	fake := fakeGo(t, "echo \"$@\" > "+record+"\nexit 7\n")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, args := range [][]string{
		{"run", "example.com/tool@v1", "-flag"},
		{"run", "github.com/air-verse/air@v1.67.4", "-tmp_dir", "x"},
		{"build", "-o", "out", "example.com/tool@latest"},
	} {
		os.Remove(record)
		c := shimCommand(t, ctx, entry, app, []string{shimDir, "/usr/bin", "/bin"}, args...)
		c.Env = append(c.Env, realGoEnv+"="+fake)
		if code := exitCode(c.Run()); code != 7 {
			t.Fatalf("go %s: status %d, want the real go's 7", strings.Join(args, " "), code)
		}
		got, _ := os.ReadFile(record)
		if strings.TrimSpace(string(got)) != strings.Join(args, " ") {
			t.Errorf("go %s: the real go got %q", strings.Join(args, " "), got)
		}
	}
}

// A terminate while the go command vuka started is slow ends vuka within a
// second, with the status a signal gives, and the go command with it.
func TestGoShimTerminateDuringTheGoCommand(t *testing.T) {
	app, _, _ := shimFixtures(t)
	shimDir, entry := selfShim(t)
	dir := t.TempDir()
	pids := filepath.Join(dir, "pids")
	fake := fakeGo(t, "echo $$ >> "+pids+"\nexec sleep 60\n")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := shimCommand(t, ctx, entry, app, []string{shimDir, "/usr/bin", "/bin"}, "build", "./...")
	c.Env = append(c.Env, realGoEnv+"="+fake)
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	if !pollUntil(20*time.Second, func() bool { return len(pidsIn(t, pids)) > 0 }) {
		t.Fatal("vuka started no go command")
	}
	start := time.Now()
	c.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-done:
		t.Logf("calls: %s", func() []byte { b, _ := os.ReadFile(pids); return b }())
		if code := exitCode(err); code != 128+int(syscall.SIGTERM) {
			t.Errorf("status %d (%v), want %d:\n%s", code, err, 128+int(syscall.SIGTERM), out.Bytes())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("vuka was still running 5s after SIGTERM")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("vuka took %s to end on SIGTERM", d)
	}
	for _, pid := range pidsIn(t, pids) {
		if !pollUntil(time.Second, func() bool { return !pidAlive(pid) }) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("the go command %d outlived vuka", pid)
		}
	}
}

// A terminate reaches the program go run started, not only go: a go that
// dies on it leaves the program behind otherwise.
func TestGoShimTerminateReachesTheProgram(t *testing.T) {
	app, _, _ := shimFixtures(t)
	writeFile(t, filepath.Join(app, "main.go"), "package main\n\nfunc main() {}\n")
	shimDir, entry := selfShim(t)
	dir := t.TempDir()
	up, got := filepath.Join(dir, "up"), filepath.Join(dir, "got")
	fake := fakeGo(t, `if [ "$1" != run ]; then exec $REALGO "$@"; fi
sh -c 'trap "echo term > `+got+`; exit 0" TERM; echo ready > `+up+`; while :; do sleep 0.05; done' &
wait
`)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := shimCommand(t, ctx, entry, app, []string{shimDir, "/usr/bin", "/bin"}, "run", ".")
	c.Env = append(c.Env, realGoEnv+"="+fake)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	if !pollUntil(30*time.Second, func() bool { _, err := os.Stat(up); return err == nil }) {
		t.Fatal("the program never started")
	}
	c.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		c.Process.Kill()
		t.Fatal("vuka was still running 10s after SIGTERM")
	}
	if !pollUntil(3*time.Second, func() bool { _, err := os.Stat(got); return err == nil }) {
		t.Error("the program was not told to stop")
	}
}

func TestProcTree(t *testing.T) {
	ps := "  1 0\n 10 1\n 11 10\n 12 10\n 13 11\n 20 1\n bad\n"
	got := treeOf(ps, 10)
	want := map[int]bool{11: true, 12: true, 13: true}
	if len(got) != len(want) {
		t.Fatalf("descendants of 10: %v", got)
	}
	for _, p := range got {
		if !want[p] {
			t.Errorf("descendants of 10: %v", got)
		}
	}
	c := exec.Command("sh", "-c", "sleep 30 & wait")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Process.Kill()
	if !pollUntil(5*time.Second, func() bool { return len(descendants(c.Process.Pid)) > 0 }) {
		t.Fatal("no descendant of a shell running sleep")
	}
}

// What vuka started and hasn't waited for, a go list under a load, stops on
// reapChildren with whatever it started.
func TestReapChildren(t *testing.T) {
	dir := t.TempDir()
	pids := filepath.Join(dir, "pids")
	c := exec.Command("sh", "-c", "sleep 60 & echo $! >> "+pids+"; sleep 60 & echo $! >> "+pids+"; wait")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	go c.Wait()
	if !pollUntil(5*time.Second, func() bool { return len(pidsIn(t, pids)) == 2 }) {
		t.Fatal("the children never started")
	}
	start := time.Now()
	reapChildren(200 * time.Millisecond)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("reapChildren took %s", d)
	}
	for _, pid := range pidsIn(t, pids) {
		if !pollUntil(time.Second, func() bool { return !pidAlive(pid) }) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("child %d outlived reapChildren", pid)
		}
	}
}
