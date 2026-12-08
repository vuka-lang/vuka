//go:build !unix && !windows

package main

import (
	"os"
	"time"
)

func descendants(pid int) []int { return nil }

func signalTree(pid int, sig os.Signal, self bool) {}

func reapChildren(grace time.Duration) {}
