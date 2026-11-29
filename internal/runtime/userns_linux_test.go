// SPDX-License-Identifier: Apache-2.0
//go:build linux

package runtime

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// TestMaybeRunUsernsProbeNeedsMarker locks the marker guard: without it the
// function must return and let the command run. A regression that unshares
// and exits here kills the test binary mid-run, which go test reports as a
// failure — every ws command would otherwise end the same way.
func TestMaybeRunUsernsProbeNeedsMarker(t *testing.T) {
	t.Setenv(usernsProbeEnv, "")
	maybeRunUsernsProbe()
}

// TestProbeChildEndsInUserns exercises the probe's parent half end to end:
// fork this test binary into a user namespace with the marker set, and the
// child must unshare the remaining container namespaces and exit 0. An
// environment that denies user namespaces (exit 69, or EPERM at the fork)
// skips — that is the condition the probe exists to report, not a defect.
func TestProbeChildEndsInUserns(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestProbeChildHelper$")
	cmd.Env = append(os.Environ(), usernsProbeEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWUSER, Pdeathsig: unix.SIGKILL}
	err := cmd.Run()
	if err == nil {
		return // the child unshared every container namespace
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == probeExitBlocked {
		t.Skip("user namespaces are blocked in this environment")
	}
	if errors.Is(err, syscall.EPERM) {
		t.Skip("fork into a user namespace is denied in this environment")
	}
	t.Fatalf("probe child: %v", err)
}

// TestProbeChildHelper is the subprocess body of TestProbeChildEndsInUserns.
// It never runs in a normal pass: the marker is only set by the fork above.
func TestProbeChildHelper(t *testing.T) {
	if os.Getenv(usernsProbeEnv) == "" {
		t.Skip("probe child only")
	}
	maybeRunUsernsProbe()
}
