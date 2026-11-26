package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestConfig(t *testing.T, content string) (string, string) {
	t.Helper()
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dotWS, "config.toml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return wsDir, path
}

// The default home location is the workspace: home_volume resolves to an
// absolute .ws/volumes under the workspace root, and the per-container
// directory is <home_volume>/<container>-home.
func TestHomeVolumeDefaultsToWorkspaceDir(t *testing.T) {
	wsDir, path := writeTestConfig(t, "")
	cfg, err := Load(path, wsDir)
	if err != nil {
		t.Fatal(err)
	}
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	if prof.HomeVolume != filepath.Join(wsDir, ".ws", "volumes") {
		t.Fatalf("HomeVolume = %q, want %q", prof.HomeVolume, filepath.Join(wsDir, ".ws", "volumes"))
	}
	prof.ContainerName = "ws-proj"
	if got, want := prof.HomeVolumeDir(), filepath.Join(wsDir, ".ws", "volumes", "ws-proj-home"); got != want {
		t.Fatalf("HomeVolumeDir() = %q, want %q", got, want)
	}
	if got, want := HomeVolumeName("ws-proj"), "ws-proj-home"; got != want {
		t.Fatalf("HomeVolumeName = %q, want %q", got, want)
	}
}

// home_volume = "engine" keeps the legacy engine-managed named volume.
func TestHomeVolumeEngineMode(t *testing.T) {
	wsDir, path := writeTestConfig(t, "[defaults]\nhome_volume = 'engine'\n")
	cfg, err := Load(path, wsDir)
	if err != nil {
		t.Fatal(err)
	}
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	if prof.HomeVolume != HomeVolumeEngine {
		t.Fatalf("HomeVolume = %q, want %q", prof.HomeVolume, HomeVolumeEngine)
	}
	if prof.HomeVolumeDir() != "" {
		t.Fatalf("HomeVolumeDir() = %q, want \"\" in engine mode", prof.HomeVolumeDir())
	}
}

// Explicit paths — relative, absolute, and ~-rooted — resolve like every
// other workspace path, and profiles override the default.
func TestHomeVolumePathResolution(t *testing.T) {
	wsDir, path := writeTestConfig(t, `
[defaults]
home_volume = 'data/vols'

[profiles.engine]
home_volume = 'engine'
`)
	cfg, err := Load(path, wsDir)
	if err != nil {
		t.Fatal(err)
	}
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(wsDir, "data", "vols"); prof.HomeVolume != want {
		t.Fatalf("relative HomeVolume = %q, want %q", prof.HomeVolume, want)
	}
	eng, err := cfg.Resolve("engine")
	if err != nil {
		t.Fatal(err)
	}
	if eng.HomeVolume != HomeVolumeEngine || eng.HomeVolumeDir() != "" {
		t.Fatalf("profile override HomeVolume = %q, want engine", eng.HomeVolume)
	}

	abs := filepath.Join(t.TempDir(), "elsewhere")
	wsDir2, path2 := writeTestConfig(t, "[defaults]\nhome_volume = '"+abs+"'\n")
	cfg2, err := Load(path2, wsDir2)
	if err != nil {
		t.Fatal(err)
	}
	prof2, err := cfg2.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	if prof2.HomeVolume != abs {
		t.Fatalf("absolute HomeVolume = %q, want %q", prof2.HomeVolume, abs)
	}
}

// A home_volume with surrounding whitespace is a typo, not a directory —
// it must fail at load, before any run tries to mount it.
func TestHomeVolumeRejectsPaddedValue(t *testing.T) {
	for _, content := range []string{
		"[defaults]\nhome_volume = ' /tmp/x '\n",
		"[profiles.bad]\nhome_volume = ' engine '\n",
	} {
		wsDir, path := writeTestConfig(t, content)
		_, err := Load(path, wsDir)
		if err == nil || !strings.Contains(err.Error(), "home_volume") {
			t.Fatalf("Load() = %v, want home_volume error for %q", err, content)
		}
	}
}

// The location is creation-baked: changing it must flag the container as
// drifted so the mount actually changes on the next run.
func TestHomeVolumePartOfFingerprint(t *testing.T) {
	dirProf := &ResolvedProfile{OS: "ubuntu", HomeMode: "isolated", HomeVolume: "/a/.ws/volumes"}
	engProf := &ResolvedProfile{OS: "ubuntu", HomeMode: "isolated", HomeVolume: HomeVolumeEngine}
	if ContainerFingerprint(dirProf, "podman", "img", "") == ContainerFingerprint(engProf, "podman", "img", "") {
		t.Fatal("engine and dir home_volume must produce different fingerprints")
	}
}

// Profiles built straight from DefaultConfig() (no Load, no workspace) must
// not anchor a volume at the process cwd — they stay engine-shaped.
func TestHomeVolumeBlankWithoutWorkspaceRoot(t *testing.T) {
	prof, err := DefaultConfig().Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	if prof.HomeVolume != "" || prof.HomeVolumeDir() != "" {
		t.Fatalf("DefaultConfig().Resolve HomeVolume = %q, want \"\" without a workspace", prof.HomeVolume)
	}
}

// Home volume data must never be committed: a fresh workspace's
// .ws/.gitignore covers volumes/, and the entry is appended to existing
// files on upgrade.
func TestGitignoreCoversVolumes(t *testing.T) {
	fresh := filepath.Join(t.TempDir(), ".ws")
	if err := os.MkdirAll(fresh, 0755); err != nil {
		t.Fatal(err)
	}
	EnsureGitignore(fresh)
	gi, err := os.ReadFile(filepath.Join(fresh, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gi), "volumes/") {
		t.Fatalf("fresh .ws/.gitignore must ignore volumes/, got:\n%s", gi)
	}

	// A pre-upgrade gitignore without the entry gains it.
	old := filepath.Join(t.TempDir(), ".ws")
	if err := os.MkdirAll(old, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, ".gitignore"), []byte("logs/\ntoken/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	EnsureGitignore(old)
	gi, err = os.ReadFile(filepath.Join(old, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gi), "volumes/") || !strings.Contains(string(gi), "logs/") {
		t.Fatalf("existing .ws/.gitignore must gain volumes/ without losing entries, got:\n%s", gi)
	}
}
