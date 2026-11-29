// SPDX-License-Identifier: Apache-2.0

package runtime

import (
	"errors"

	goRuntime "runtime"
)

// ErrUsernsBlocked reports that the kernel refused the namespace creations
// a spod container start needs.
var ErrUsernsBlocked = errors.New("unprivileged user namespaces are blocked")

// CheckSpodUserns probes whether this binary may create the namespaces a
// spod container start needs (user, mount, PID, IPC, UTS). Only Linux has
// the embedded engine, so other platforms have nothing to check.
func CheckSpodUserns() error {
	if goRuntime.GOOS != "linux" {
		return nil
	}
	return checkSpodUserns()
}

// MaybeRunUsernsProbe is the probe child's entry point, dispatched from
// main: the probe re-executes this binary in a fresh user namespace, and
// the child must not start a workspace command. It never returns when the
// probe marker is set.
func MaybeRunUsernsProbe() {
	if goRuntime.GOOS != "linux" {
		return
	}
	maybeRunUsernsProbe()
}
