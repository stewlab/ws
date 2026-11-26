//go:build unix

package services

import "syscall"

// killPid sends SIGKILL to a process.
func killPid(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}
