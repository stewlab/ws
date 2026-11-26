//go:build !linux && !darwin

package runtime

// platformSharedRoots returns nil on the remaining platforms: their
// engines are not VM-gated by ws (matching pre-seam behavior, where every
// host path was bindable).
func platformSharedRoots() []string { return nil }

// platformShareableFS is a no-op on the remaining platforms: engines are
// not VM-gated by ws.
func platformShareableFS(string) error { return nil }
