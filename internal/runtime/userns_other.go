// SPDX-License-Identifier: Apache-2.0
//go:build !linux

package runtime

import (
	"errors"
)

// checkSpodUserns is unreachable on this platform: CheckSpodUserns gates on
// Linux, where the embedded engine lives.
func checkSpodUserns() error {
	return errors.New("the spod userns probe requires Linux")
}

// maybeRunUsernsProbe mirrors the Linux probe child; the marker is only
// ever set by the Linux probe parent.
func maybeRunUsernsProbe() {}
