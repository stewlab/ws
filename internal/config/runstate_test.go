package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func resolvedForFingerprint() *ResolvedProfile {
	cfg := DefaultConfig()
	prof, err := cfg.Resolve("default")
	if err != nil {
		panic(err)
	}
	return prof
}

func TestContainerFingerprintDeterministic(t *testing.T) {
	a := ContainerFingerprint(resolvedForFingerprint(), "spod", "ws-x:latest", "recipe")
	b := ContainerFingerprint(resolvedForFingerprint(), "spod", "ws-x:latest", "recipe")
	if a != b {
		t.Fatalf("identical inputs produced different fingerprints: %s != %s", a, b)
	}
	if len(a) != 64 {
		t.Fatalf("expected sha256 hex, got %q", a)
	}
}

func TestContainerFingerprintTracksCreationBakedFields(t *testing.T) {
	base := ContainerFingerprint(resolvedForFingerprint(), "spod", "ws-x:latest", "recipe")

	changeMounts := resolvedForFingerprint()
	changeMounts.Mounts = append(changeMounts.Mounts, MountSpec{Source: "/a", Target: "/a"})
	changeEnvs := resolvedForFingerprint()
	changeEnvs.Envs["NEW"] = "1"
	changeShm := resolvedForFingerprint()
	changeShm.ShmSize = "4g"
	changeHardware := resolvedForFingerprint()
	changeHardware.Hardware.KVM = false
	changeRecipe := ContainerFingerprint(resolvedForFingerprint(), "spod", "ws-x:latest", "other-recipe")
	changeDialect := ContainerFingerprint(resolvedForFingerprint(), "podman", "ws-x:latest", "recipe")

	for name, got := range map[string]string{
		"mounts":   ContainerFingerprint(changeMounts, "spod", "ws-x:latest", "recipe"),
		"envs":     ContainerFingerprint(changeEnvs, "spod", "ws-x:latest", "recipe"),
		"shm":      ContainerFingerprint(changeShm, "spod", "ws-x:latest", "recipe"),
		"hardware": ContainerFingerprint(changeHardware, "spod", "ws-x:latest", "recipe"),
		"recipe":   changeRecipe,
		"dialect":  changeDialect,
	} {
		if got == base {
			t.Errorf("fingerprint must change when %s change", name)
		}
	}
}

func TestContainerFingerprintIgnoresExecTimeFields(t *testing.T) {
	base := ContainerFingerprint(resolvedForFingerprint(), "spod", "ws-x:latest", "recipe")

	changeShell := resolvedForFingerprint()
	changeShell.Shell = "/bin/zsh"
	changeTerminal := resolvedForFingerprint()
	changeTerminal.Terminal = "foot"

	for name, got := range map[string]string{
		"shell":    ContainerFingerprint(changeShell, "spod", "ws-x:latest", "recipe"),
		"terminal": ContainerFingerprint(changeTerminal, "spod", "ws-x:latest", "recipe"),
	} {
		if got != base {
			t.Errorf("fingerprint must not change for exec-time-only %s change", name)
		}
	}
}

func TestRecipeHash(t *testing.T) {
	if got := RecipeHash(nil, []byte("pkgs")); got != "" {
		t.Errorf("no Containerfile must hash empty, got %q", got)
	}
	base := RecipeHash([]byte("FROM x"), []byte("pkg1"))
	if base == "" {
		t.Fatal("expected a hash for real inputs")
	}
	if got := RecipeHash([]byte("FROM x"), []byte("pkg1")); got != base {
		t.Error("identical recipes must hash identically")
	}
	if got := RecipeHash([]byte("FROM y"), []byte("pkg1")); got == base {
		t.Error("Containerfile change must change the hash")
	}
	if got := RecipeHash([]byte("FROM x"), []byte("pkg2")); got == base {
		t.Error("packages change must change the hash")
	}
}

func TestRunStateRoundTrip(t *testing.T) {
	wsRoot := t.TempDir()

	states, err := LoadState(wsRoot)
	if err != nil {
		t.Fatalf("absent state file must load as empty map: %v", err)
	}
	if len(states) != 0 {
		t.Fatalf("expected empty map, got %v", states)
	}

	now := time.Now().Truncate(time.Second)
	first := RunState{ContainerName: "ws-a", ImageTag: "ws-a:latest", ImageInputs: "r1", ContainerHash: "h1", CreatedAt: now}
	second := RunState{ContainerName: "ws-b", ImageTag: "ws-b:latest", ImageInputs: "r2", ContainerHash: "h2", CreatedAt: now}
	if err := SaveState(wsRoot, "default", first); err != nil {
		t.Fatal(err)
	}
	if err := SaveState(wsRoot, "alpine", second); err != nil {
		t.Fatal(err)
	}

	states, err = LoadState(wsRoot)
	if err != nil {
		t.Fatal(err)
	}
	if got := states["default"]; got.ContainerName != "ws-a" || got.ContainerHash != "h1" {
		t.Errorf("default entry did not round-trip: %+v", got)
	}
	if got := states["alpine"]; got.ImageInputs != "r2" {
		t.Errorf("alpine entry did not round-trip: %+v", got)
	}

	if err := DeleteState(wsRoot, "alpine"); err != nil {
		t.Fatal(err)
	}
	states, _ = LoadState(wsRoot)
	if _, ok := states["alpine"]; ok {
		t.Error("DeleteState left the profile behind")
	}
	if _, ok := states["default"]; !ok {
		t.Error("DeleteState dropped an unrelated profile")
	}

	// State files are private to the user who ran ws.
	info, err := os.Stat(StatePath(wsRoot))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("state file mode is %v, want 0600", info.Mode().Perm())
	}
}

func TestEnsureGitignoreCoversRunState(t *testing.T) {
	wsDir := filepath.Join(t.TempDir(), ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	EnsureGitignore(wsDir)
	data, err := os.ReadFile(filepath.Join(wsDir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "run-state.json") {
		t.Errorf("generated .gitignore must ignore run-state.json:\n%s", data)
	}
}
