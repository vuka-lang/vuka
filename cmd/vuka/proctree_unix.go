//go:build unix

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// descendants are the processes pid started, and those they started, read
// from ps: what a stop must reach beyond the process it signals, the go
// list a build waits on, the program go run started.
func descendants(pid int) []int {
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		return nil
	}
	return treeOf(string(out), pid)
}

// treeOf reads ps's "pid ppid" lines for the descendants of root.
func treeOf(ps string, root int) []int {
	kids := map[int][]int{}
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			kids[ppid] = append(kids[ppid], pid)
		}
	}
	var all []int
	for queue := []int{root}; len(queue) > 0; {
		p := queue[0]
		queue = queue[1:]
		for _, k := range kids[p] {
			all = append(all, k)
			queue = append(queue, k)
		}
	}
	return all
}

// signalTree sends sig to the descendants of pid, and to pid itself when
// self is set.
func signalTree(pid int, sig os.Signal, self bool) {
	s, ok := sig.(syscall.Signal)
	if !ok {
		return
	}
	if self {
		syscall.Kill(pid, s)
	}
	for _, p := range descendants(pid) {
		syscall.Kill(p, s)
	}
}

// reapChildren ends what vuka started and hasn't waited for: it asks them
// to stop, and kills the ones still there after grace.
func reapChildren(grace time.Duration) {
	me := os.Getpid()
	signalTree(me, syscall.SIGTERM, false)
	for deadline := time.Now().Add(grace); len(descendants(me)) > 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	signalTree(me, syscall.SIGKILL, false)
}
