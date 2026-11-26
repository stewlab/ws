package cli

import (
	"os"
	"path/filepath"
	"testing"

	"ws/internal/config"
	"ws/internal/runtime"
)

// TestEnsureHomeMountSources locks the shared-state promise: default mounts
// under $HOME are created when missing so BuildRunArgs actually mounts them
// (missing sources were silently skipped, so ~/.local/share/stewlab never
// came into being on fresh hosts). Paths outside $HOME must never be
// created by ws.
func TestEnsureHomeMountSources(t *testing.T) {
	home := t.TempDir()
	h := &runtime.HostInfo{HomeDir: home}
	outside := filepath.Join(t.TempDir(), "run", "media", "drive")

	ensureHomeMountSources(h,
		[]config.MountSpec{
			{Source: "~/.local/share/stewlab", Target: "~/.local/share/stewlab"},
			{Source: filepath.Join(home, "agents", "skills"), Target: "/x"},
			{Source: outside, Target: "/y"},       // not under $HOME: untouched
			{Source: "/etc/passwd", Target: "/z"}, // exists, foreign: untouched
		})

	for _, want := range []string{
		filepath.Join(home, ".local", "share", "stewlab"),
		filepath.Join(home, "agents", "skills"),
	} {
		if fi, err := os.Stat(want); err != nil || !fi.IsDir() {
			t.Errorf("expected home mount source %s to be created (err=%v)", want, err)
		}
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Errorf("source outside $HOME must not be created by ws: %s (err=%v)", outside, err)
	}
}
