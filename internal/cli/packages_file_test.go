package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/config"
	"ws/internal/osinfo"
)

// TestStagePackagesFile pins the packages_file layering contract: a profile
// package list overlays the built-in template's packages.txt, but never a
// workspace recipe's own file — the recipe is the workspace's authority.
func TestStagePackagesFile(t *testing.T) {
	ubu, err := osinfo.Get("ubuntu")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("no packages_file is a no-op", func(t *testing.T) {
		ctx := t.TempDir()
		if err := stagePackagesFile(&config.ResolvedProfile{}, ubu, t.TempDir(), ctx); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, err := os.Stat(filepath.Join(ctx, "packages.txt")); !os.IsNotExist(err) {
			t.Fatal("packages.txt must not be created without packages_file")
		}
	})

	t.Run("layers onto the built-in template build", func(t *testing.T) {
		ws := t.TempDir()
		if err := os.WriteFile(filepath.Join(ws, "dev-pkgs.txt"), []byte("htop\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx := t.TempDir()
		prof := &config.ResolvedProfile{PackagesFile: "dev-pkgs.txt"}
		if err := stagePackagesFile(prof, ubu, ws, ctx); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(ctx, "packages.txt"))
		if err != nil || strings.TrimSpace(string(got)) != "htop" {
			t.Fatalf("packages.txt = %q, %v; want htop", got, err)
		}
	})

	t.Run("never clobbers a workspace recipe", func(t *testing.T) {
		ws := t.TempDir()
		recipeDir := filepath.Join(ws, ".ws", "container", "os", "ubuntu")
		if err := os.MkdirAll(recipeDir, 0o755); err != nil {
			t.Fatal(err)
		}
		own := filepath.Join(recipeDir, "packages.txt")
		if err := os.WriteFile(own, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(recipeDir, "Containerfile"), []byte("FROM x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws, "overlay.txt"), []byte("overlay\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if !ubu.HasWorkspaceRecipe(ws) {
			t.Fatal("HasWorkspaceRecipe must see .ws/container/os/ubuntu/Containerfile")
		}
		if err := stagePackagesFile(&config.ResolvedProfile{PackagesFile: "overlay.txt"}, ubu, ws, recipeDir); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got, err := os.ReadFile(own)
		if err != nil || strings.TrimSpace(string(got)) != "mine" {
			t.Fatalf("recipe packages.txt = %q, %v; must stay untouched", got, err)
		}
	})

	t.Run("missing file fails loudly", func(t *testing.T) {
		err := stagePackagesFile(&config.ResolvedProfile{PackagesFile: "nope.txt"}, ubu, t.TempDir(), t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "packages_file") {
			t.Fatalf("want packages_file error, got %v", err)
		}
	})
}
