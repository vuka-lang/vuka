//go:build windows

package main

import (
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// descendants are the processes pid started, and those they started, read
// from a snapshot of the process table: what a stop must reach beyond the
// process it signals, the go list a build waits on, the program go run
// started.
func descendants(pid int) []int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	kids := map[int][]int{}
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		kids[int(e.ParentProcessID)] = append(kids[int(e.ParentProcessID)], int(e.ProcessID))
	}
	var all []int
	for queue := []int{pid}; len(queue) > 0; {
		p := queue[0]
		queue = queue[1:]
		for _, k := range kids[p] {
			if k == pid { // a recycled parent id
				continue
			}
			all = append(all, k)
			queue = append(queue, k)
		}
	}
	return all
}

func terminateProcess(pid int) {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	windows.TerminateProcess(h, 1)
}

// signalTree ends the descendants of pid, and pid itself when self is set:
// Windows has no signal to send them but the end of the process.
func signalTree(pid int, _ os.Signal, self bool) {
	for _, p := range descendants(pid) {
		terminateProcess(p)
	}
	if self {
		terminateProcess(pid)
	}
}

// reapChildren ends what vuka started and hasn't waited for.
func reapChildren(grace time.Duration) {
	me := os.Getpid()
	signalTree(me, nil, false)
	for deadline := time.Now().Add(grace); len(descendants(me)) > 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
}
