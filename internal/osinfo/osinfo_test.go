package osinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ws/internal/template"
)

func TestGet(t *testing.T) {
	d, err := Get("arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Name != "Arch Linux" {
		t.Errorf("expected 'Arch Linux', got %s", d.Name)
	}
	if d.PackageManager != "pacman" {
		t.Errorf("expected 'pacman', got %s", d.PackageManager)
	}

	_, err = Get("invalid-distro")
	if err == nil {
		t.Errorf("expected error for invalid distro, got nil")
	}
}

func TestList(t *testing.T) {
	distros := List()
	if len(distros) != 5 {
		t.Errorf("expected 5 OSes, got %d", len(distros))
	}
	expectedOrder := []string{"arch", "ubuntu", "fedora", "alpine", "freebsd"}
	for i, expected := range expectedOrder {
		if distros[i].ID != expected {
			t.Errorf("expected index %d to be %s, got %s", i, expected, distros[i].ID)
		}
	}
}

// Ejected templates live under .ws/container/os/<id>; the previous distros/
// spelling and a top-level container/ from older workspaces still resolve so
// existing checkouts keep building.
func TestResolveContainerfilePathPrefersWsContainer(t *testing.T) {
	root := t.TempDir()
	arch, err := Get("arch")
	if err != nil {
		t.Fatal(err)
	}

	ws := filepath.Join(root, "ws-container")
	if err := os.MkdirAll(filepath.Join(ws, ".ws", "container", "os", "arch"), 0755); err != nil {
		t.Fatal(err)
	}
	canonical := filepath.Join(ws, ".ws", "container", "os", "arch", "Containerfile")
	if err := os.WriteFile(canonical, []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfPath, ctx, err := arch.ResolveContainerfilePath("", ws)
	if err != nil || cfPath != canonical || ctx != filepath.Dir(canonical) {
		t.Fatalf("canonical .ws/container/os not preferred: %q, %q, %v", cfPath, ctx, err)
	}

	// A workspace still using the distros/ spelling resolves through it.
	legacyWs := filepath.Join(root, "legacy-distros")
	if err := os.MkdirAll(filepath.Join(legacyWs, ".ws", "container", "distros", "arch"), 0755); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(legacyWs, ".ws", "container", "distros", "arch", "Containerfile")
	if err := os.WriteFile(legacy, []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfPath, _, err = arch.ResolveContainerfilePath("", legacyWs)
	if err != nil || cfPath != legacy {
		t.Fatalf("legacy distros/ fallback broken: %q, %v", cfPath, err)
	}

	// And the pre-.ws top-level container/ keeps working.
	legacyWs2 := filepath.Join(root, "legacy-container")
	if err := os.MkdirAll(filepath.Join(legacyWs2, "container", "distros", "arch"), 0755); err != nil {
		t.Fatal(err)
	}
	legacy2 := filepath.Join(legacyWs2, "container", "distros", "arch", "Containerfile")
	if err := os.WriteFile(legacy2, []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfPath, _, err = arch.ResolveContainerfilePath("", legacyWs2)
	if err != nil || cfPath != legacy2 {
		t.Fatalf("top-level container/ fallback broken: %q, %v", cfPath, err)
	}
}

// A workspace with no ejected template resolves the Containerfile from the
// embedded tree, which is laid out under images/os/<id> (older exported caches
// may still carry the distros/ spelling).
func TestResolveContainerfilePathEmbeddedFallback(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	arch, err := Get("arch")
	if err != nil {
		t.Fatal(err)
	}
	template.SetFS(fstest.MapFS{
		"templates/images/os/arch/Containerfile": &fstest.MapFile{Data: []byte("FROM scratch\n")},
	})

	cfPath, ctx, err := arch.ResolveContainerfilePath("", t.TempDir())
	if err != nil {
		t.Fatalf("embedded fallback failed: %v", err)
	}
	if !strings.HasSuffix(cfPath, filepath.Join("os", "arch", "Containerfile")) {
		t.Fatalf("expected the embedded os/arch layout, got %q", cfPath)
	}
	if ctx != filepath.Dir(cfPath) {
		t.Fatalf("build context mismatch: %q vs %q", ctx, filepath.Dir(cfPath))
	}
}

func TestCapabilityTableSanity(t *testing.T) {
	for _, d := range List() {
		if len(d.SupportedGuiModes) == 0 {
			t.Errorf("%s lists no gui modes", d.ID)
		}
		if !d.SupportsGuiMode("none") {
			t.Errorf("%s must always support headless mode", d.ID)
		}
		if d.DefaultShell == "" {
			t.Errorf("%s has no default shell", d.ID)
		}
		// A terminal default is only meaningful when a GUI session could
		// launch it; freebsd is headless-only and says so with "".
		if len(d.SupportedGuiModes) == 1 && d.DefaultTerminal != "" {
			t.Errorf("%s is headless-only but defaults terminal %q", d.ID, d.DefaultTerminal)
		}
		if len(d.SupportedArches) == 0 {
			t.Errorf("%s lists no architectures", d.ID)
		}
	}
}
