//go:build windows

package runtime

import "os"

// forwardableSignals is the interrupt-only subset Windows has; there is no
// SIGQUIT for the child to handle.
func forwardableSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}

// killPid terminates a process. Windows has no process groups, so a negative
// pid is meaningless and left alone.
func killPid(pid int) error {
	if pid <= 1 {
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
