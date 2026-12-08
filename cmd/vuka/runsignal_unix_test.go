//go:build unix

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestRunSignalSkipsErrorReport: a program vuka run started, stopped by a
// signal, ends vuka at once with what it wrote on stderr as written, never
// read as a build's errors.
func TestRunSignalSkipsErrorReport(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	vuka := buildVuka(t)
	repo, _ := filepath.Abs("../..")
	root := t.TempDir()
	started := filepath.Join(root, "started")
	files := map[string]string{
		"go.mod": "module example.com/tool\n\ngo 1.25.0\n\nrequire github.com/vuka-lang/vuka/v2 v2.0.0\n\nreplace github.com/vuka-lang/vuka/v2 => " + repo + "\n",
		"main.go": `package main

import (
	"fmt"
	"os"
	"os/signal"

	_ "github.com/vuka-lang/vuka/v2"
)

func main() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	// A child build's failure, as a watcher prints it.
	fmt.Fprint(os.Stderr, "# example.com/tool\nmain.go:1:1: undefined: x\n")
	os.WriteFile(os.Getenv("STARTED"), nil, 0o644)
	<-sig
	fmt.Fprintln(os.Stderr, "see you again")
	os.Exit(2)
}
`,
	}
	for name, src := range files {
		writeFile(t, filepath.Join(root, name), src)
	}
	// A go on PATH that notes each command it runs, before the real one.
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin, log := t.TempDir(), filepath.Join(root, "go.log")
	writeFile(t, filepath.Join(bin, "go"), "#!/bin/sh\necho \"$1\" >> "+log+"\nexec "+realGo+" \"$@\"\n")
	if err := os.Chmod(filepath.Join(bin, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	c := exec.Command(vuka, "run", ".")
	c.Dir = root
	c.Stderr = &stderr
	c.Env = append(os.Environ(), "STARTED="+started, "GOFLAGS=-mod=mod", "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "VUKA_REAL_GO="+realGo)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- c.Wait() }()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			c.Process.Kill()
			t.Fatal("the program never started")
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.WriteFile(log, nil, 0o644)
	// The whole group, as a terminal's Ctrl-C reaches it.
	syscall.Kill(-c.Process.Pid, syscall.SIGINT)
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		t.Fatal("vuka didn't end within 10s of the signal")
	}
	if ran, _ := os.ReadFile(log); len(ran) > 0 {
		t.Errorf("after the signal vuka ran go %s", strings.Join(strings.Fields(string(ran)), ", go "))
	}
	for _, want := range []string{"main.go:1:1: undefined: x\n", "see you again\n"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr lacks %q as the program wrote it:\n%s", want, stderr.String())
		}
	}
}
