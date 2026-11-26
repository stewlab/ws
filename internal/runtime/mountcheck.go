package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// VM-backed engines (podman machine, Apple container) can only bind-mount
// host paths inside their configured shares. SharedRoots returns those
// prefixes; nil means "any host path is bindable" (native Linux engines).
//
// On darwin the prefixes come from the active podman machine's config
// (see mountcheck_darwin.go) — shares added at init or by editing the
// machine config are honored; the stock defaults apply when detection
// fails. A failed run on the Mac should start here.
var sharedRootsOverride func() []string

// SharedRoots returns the host path prefixes the active runtime can bind.
func SharedRoots() []string {
	if sharedRootsOverride != nil {
		return sharedRootsOverride()
	}
	return platformSharedRoots()
}

// hostZoneShareable reports whether /etc/localtime can be bind-mounted.
func hostZoneShareable() bool {
	return len(SharedRoots()) == 0
}

// localtimeExists reports whether the host carries /etc/localtime. It is a
// package var so tests can pin it: the golden argv files must not depend on
// the build environment's timezone setup.
var localtimeExists = func() bool {
	_, err := os.Stat("/etc/localtime")
	return err == nil
}

// shareProbeBin is configured once at startup from the active runtime
// module (ConfigureShareProbe): machine-backed engines expose their VM's
// share list via `<bin> machine inspect` plus the machine config JSON,
// and SharedRoots honors those shares instead of the stock defaults.
// Empty (native engines, daemon-style engines, not yet configured) keeps
// the defaults.
var shareProbeBin string

// ConfigureShareProbe enables dynamic share-root detection when the active
// runtime is a managed-VM engine ("machine" reachability in its module
// definition). No-op otherwise, so daemon engines keep the stock roots.
func ConfigureShareProbe(h *HostInfo) {
	if h == nil || h.Def == nil || h.Def.Connection.Reachability != "machine" {
		return
	}
	shareProbeBin = h.RuntimeBin
}

// checkBindVisible validates that a host path is inside a share the VM
// runtime can mount AND on a filesystem the runtime can serve, with one
// actionable error naming the path and fix.
func checkBindVisible(hostPath string) error {
	roots := SharedRoots()
	if len(roots) == 0 {
		return nil
	}
	abs, err := filepath.Abs(hostPath)
	if err != nil {
		return nil // unresolved paths fall through to the engine's own error
	}
	// The filesystem check comes first: a FAT-family path fails even when
	// a share is added for it, so leading with the share-roots remedy
	// would send the user down a fix that cannot work.
	if err := platformShareableFS(abs); err != nil {
		return err
	}
	for _, root := range roots {
		if abs == root || strings.HasPrefix(abs, root+string(filepath.Separator)) {
			return nil
		}
	}
	return fmt.Errorf("%s is outside the container engine's shared folders %v — move the workspace under a shared root (e.g. /Users), or add a share: \"<engine> machine init --volume %s:%s\" when creating a new machine; for an existing machine, see docs/macos-setup.md › \"Adding a share\"", abs, roots, abs, abs)
}
