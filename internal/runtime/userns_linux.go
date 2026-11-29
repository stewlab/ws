// SPDX-License-Identifier: Apache-2.0
//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// A spod container start forks into a user namespace and then unshares the
// remaining container namespaces. Ubuntu 23.10 and later restrict
// unprivileged user namespaces with AppArmor, which denies the second
// unshare with EPERM and surfaces as libcontainer's opaque "can't get
// final child's PID from pipe" error. The probe below performs the same
// sequence before ws spends minutes on a build that cannot start.

// usernsProbeEnv marks the re-executed probe child; probeExitBlocked is its
// exit code for a denied unshare (EX_UNAVAILABLE from sysexits.h).
const (
	usernsProbeEnv   = "_WS_USERNS_PROBE"
	probeExitBlocked = 69
)

// checkSpodUserns probes the namespace sequence of a spod container start:
// fork into a user namespace, then unshare mount, PID, IPC and UTS
// (specconv.ToRootless drops the network and cgroup namespaces, so those
// never apply). AppArmor mediates per binary, so the probe re-executes this
// ws binary itself: a passing probe implies the engine will pass, and a
// blocked one names the two remedies.
//
// Returns ErrUsernsBlocked when the kernel denies the namespaces and an
// unrelated error when the probe itself is inconclusive; nil means
// container starts can succeed.
func checkSpodUserns() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolving the probe binary: %w", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), usernsProbeEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWUSER, Pdeathsig: unix.SIGKILL}
	err = cmd.Run()
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == probeExitBlocked {
		return fmt.Errorf("%w: this kernel denies the unshares (AppArmor restriction on Ubuntu 23.10 and later); load an AppArmor profile granting \"userns,\" to %s, or run: sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0", ErrUsernsBlocked, exe)
	}
	if errors.Is(err, syscall.EPERM) {
		// The fork into the user namespace was denied outright.
		return fmt.Errorf("%w: fork into a user namespace was denied (AppArmor restriction on Ubuntu 23.10 and later); load an AppArmor profile granting \"userns,\" to %s, or run: sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0", ErrUsernsBlocked, exe)
	}
	return fmt.Errorf("userns probe: %w", err)
}

// maybeRunUsernsProbe is the probe child: the parent forked it into a fresh
// user namespace after setting usernsProbeEnv, so the remaining namespaces
// are what a container start will ask for. Reports the outcome via exit
// code. An unmarked process must fall through — this runs before every
// ws command, not only under the probe.
func maybeRunUsernsProbe() {
	if os.Getenv(usernsProbeEnv) == "" {
		return
	}
	if err := unix.Unshare(unix.CLONE_NEWNS | unix.CLONE_NEWPID | unix.CLONE_NEWIPC | unix.CLONE_NEWUTS); err != nil {
		if errors.Is(err, unix.EPERM) {
			os.Exit(probeExitBlocked)
		}
		os.Exit(1)
	}
	os.Exit(0)
}
