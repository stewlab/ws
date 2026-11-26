//go:build windows

package cli

import (
	"errors"
	"os/exec"

	spodcli "github.com/stewlab/spod/pkg/cli"
)

// spodExitCode maps an error from the embedded runtime to a process exit
// code. Windows has no unix wait API, so plain exit codes pass through.
func spodExitCode(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return spodcli.ExitCode(err)
}
