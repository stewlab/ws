//go:build linux

package runtime

// platformSharedRoots returns nil on Linux: native engines bind any path.
func platformSharedRoots() []string { return nil }

// platformShareableFS is a no-op on Linux: native engines bind any
// filesystem.
func platformShareableFS(string) error { return nil }
