//go:build !unix

package main

import (
	"os"
	"time"
)

func signalTree(pid int, sig os.Signal, self bool) {}

func reapChildren(grace time.Duration) {}
