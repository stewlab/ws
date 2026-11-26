//go:build windows

package services

import "os"

// killPid terminates a process. The EPERM userns-keeper fallback in the
// caller can never trigger here: Windows Kill is TerminateProcess, which
// does not fail with EPERM.
func killPid(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
