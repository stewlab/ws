package runtime

import (
	"strings"
	"testing"
)

func TestBindPreflight(t *testing.T) {
	// Every subtest restores the PREVIOUS override: the package TestMain
	// pins an ambient override, and restoring to nil instead of the prior
	// value leaked real-platform gating into later tests (only visible on
	// hosts with actual shared-root restrictions, e.g. the darwin runner).
	prev := sharedRootsOverride
	t.Cleanup(func() { sharedRootsOverride = prev })
	t.Run("no-shares-any-path", func(t *testing.T) {
		sharedRootsOverride = func() []string { return nil }
		defer func() { sharedRootsOverride = prev }()
		if err := checkBindVisible("/var/lib/anything"); err != nil {
			t.Fatalf("native engines bind any path: %v", err)
		}
		if !hostZoneShareable() {
			t.Fatal("no shares => /etc/localtime bindable")
		}
	})
	t.Run("vm-shares-gate", func(t *testing.T) {
		sharedRootsOverride = func() []string { return []string{"/Users"} }
		defer func() { sharedRootsOverride = prev }()
		if err := checkBindVisible("/Users/dev/proj"); err != nil {
			t.Fatalf("path under a share must pass: %v", err)
		}
		if hostZoneShareable() {
			t.Fatal("shares present => /etc/localtime not bindable")
		}
		err := checkBindVisible("/opt/secret-project")
		if err == nil || !strings.Contains(err.Error(), "/opt/secret-project") || !strings.Contains(err.Error(), "shared") {
			t.Fatalf("path outside shares must fail with the path and fix: %v", err)
		}
	})
}
