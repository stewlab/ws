package runtime

import (
	"os"
	"testing"
)

// TestMain pins the platform seams for the whole package so argv-contract
// tests are deterministic on every host: binds are not gated by VM shared
// folders (the mountcheck tests override this per-test), and the golden
// run pins the /etc/localtime probe itself.
func TestMain(m *testing.M) {
	sharedRootsOverride = func() []string { return nil }
	os.Exit(m.Run())
}
