//go:build windows

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func pollUntil(d time.Duration, cond func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

// What vuka started and hasn't waited for, a go list under a load, ends on
// reapChildren with whatever it started.
func TestReapChildren(t *testing.T) {
	c := exec.Command("cmd", "/c", "ping -n 60 127.0.0.1 > nul")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	go c.Wait()
	if !pollUntil(10*time.Second, func() bool { return len(descendants(os.Getpid())) >= 2 }) {
		t.Fatal("no child and grandchild of this process")
	}
	start := time.Now()
	reapChildren(200 * time.Millisecond)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("reapChildren took %s", d)
	}
	if !pollUntil(3*time.Second, func() bool { return len(descendants(os.Getpid())) == 0 }) {
		t.Errorf("processes outlived reapChildren: %v", descendants(os.Getpid()))
	}
}

// A Ctrl+Break during a slow go command ends the shim within a few seconds,
// and the go command with it. It is skipped where the test has no console
// to send the event through.
func TestGoShimBreakDuringTheGoCommand(t *testing.T) {
	app, _, _ := shimFixtures(t)
	shimDir, entry := selfShim(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "fakego.exe")
	in, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(fake)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	in.Close()
	out.Close()
	pidFile := filepath.Join(dir, "pid")

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := shimCommand(t, ctx, entry, app, []string{shimDir, os.Getenv("SystemRoot") + `\System32`}, "build", "./...")
	c.Env = append(c.Env, realGoEnv+"="+fake, fakeGoEnv+"="+pidFile)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	if !pollUntil(30*time.Second, func() bool { _, err := os.Stat(pidFile); return err == nil }) {
		c.Process.Kill()
		t.Fatal("vuka started no go command")
	}
	time.Sleep(200 * time.Millisecond)
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(c.Process.Pid)); err != nil {
		c.Process.Kill()
		t.Skipf("no console to send Ctrl+Break through: %v", err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		c.Process.Kill()
		t.Fatal("vuka was still running 10s after Ctrl+Break")
	}
	b, _ := os.ReadFile(pidFile)
	pid, _ := strconv.Atoi(string(b))
	if pid != 0 && !pollUntil(5*time.Second, func() bool { return !processAlive(pid) }) {
		t.Errorf("the go command %d outlived vuka", pid)
	}
}
