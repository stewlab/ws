package web

import (
	"os"
	"path/filepath"
	"testing"

	"ws/internal/template"
)

// TestMain pins the embedded-template FS to the repository root (absolute,
// so per-test chdir cannot break it): runtime/OS module discovery must work
// in the web test binary exactly as it does in production.
func TestMain(m *testing.M) {
	if template.TemplateFS == nil {
		if abs, err := filepath.Abs(filepath.Join("..", "..")); err == nil {
			if st, err := os.Stat(abs); err == nil && st.IsDir() {
				template.SetFS(os.DirFS(abs))
			}
		}
	}
	os.Exit(m.Run())
}
