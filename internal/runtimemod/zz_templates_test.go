package runtimemod

import (
	"os"
	"path/filepath"
	"testing"

	"ws/internal/template"
)

// TestMain pins the embedded-template FS to the repository's templates
// directory (absolute, so per-test chdir cannot break it) for packages
// that read templates outside main's embed wiring.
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
