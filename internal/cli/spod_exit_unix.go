//go:build unix

package cli

import (
	"errors"
	"os/exec"
	"syscall"

	spodcli "github.com/stewlab/spod/pkg/cli"
)

// spodExitCode maps an error from the embedded runtime to a process exit
// code. The attach path re-executes the spod CLI as a child process, whose
// failures surface as *exec.ExitError; the container's exit status must pass
// through instead of collapsing to a generic failure. syscall.WaitStatus is
// the unix wait API — every unix platform propagates signal deaths.
func spodExitCode(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exitErr.ExitCode()
	}
	return spodcli.ExitCode(err)
}
