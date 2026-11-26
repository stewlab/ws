//go:build unix

package runtime

import (
	"os"
	"syscall"
)

// forwardableSignals are the interactive signals the parent ignores while a
// child command runs, so the child (e.g. an interactive shell) handles
// Ctrl+C and Ctrl+\ itself.
func forwardableSignals() []os.Signal {
	return []os.Signal{syscall.SIGINT, syscall.SIGQUIT}
}

// killPid sends SIGKILL to a process; a negative pid targets its process group.
func killPid(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}
