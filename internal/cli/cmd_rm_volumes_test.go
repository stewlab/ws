package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/config"
	"ws/internal/runtime"
)

// fakeVolumeRuntime writes a shell script masquerading as a runtime binary
// that reports one stopped container and, optionally, one named volume
// whose data lives in srcDir (a real directory, so the backup fast path
// works). The volume listing is stateful: `volume rm` makes it disappear,
// like a real engine.
func fakeVolumeRuntime(t *testing.T, containerName string, srcDir string) string {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "volume-exists")
	// A custom runtime_bin makes ws fall back to the docker dialect
	// ("container inspect ..."), while a native podman name uses bare
	// "inspect --format ..."; handle both.
	script := "#!/bin/sh\ncase \"$1 $2\" in\n" +
		"  \"inspect --format\") echo 'exited|sleep infinity|test-img'; exit 0;;\n" +
		"  \"container inspect\") echo 'exited|sleep infinity|test-img'; exit 0;;\n"
	if srcDir != "" {
		if err := os.WriteFile(state, []byte("1"), 0644); err != nil {
			t.Fatal(err)
		}
		script += "  \"volume ls\") if [ -f \"" + state + "\" ]; then echo '" + containerName + "-home|local|" + srcDir + "'; fi; exit 0;;\n" +
			"  \"volume rm\") rm -f \"" + state + "\"; exit 0;;\n"
	}
	script += "esac\nexit 0\n"
	bin := filepath.Join(dir, "fake-runtime")
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func setupVolumesWorkspace(t *testing.T, homeVolumeLine string, containerName string, fakeBin string) string {
	t.Helper()
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}
	cfg := "version = \"1\"\n\n[defaults]\nruntime = \"podman\"\nruntime_bin = \"" + fakeBin + "\"\ncontainer_name = \"" + containerName + "\"\nhome_mode = \"isolated\"\n" + homeVolumeLine
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	return wsDir
}

// seedHomeDir creates the dir-mode home volume directory with a marker file.
func seedHomeDir(t *testing.T, wsDir, containerName string) string {
	t.Helper()
	homeDir := filepath.Join(wsDir, ".ws", "volumes", containerName+"-home")
	if err := os.MkdirAll(homeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(homeDir, "marker.txt"), []byte("home data"), 0644); err != nil {
		t.Fatal(err)
	}
	return homeDir
}

// ws rm keeps home data by default and says where it lives.
func TestRmKeepsHomeVolumeDirByDefault(t *testing.T) {
	fake := fakeVolumeRuntime(t, "test-rm-keep", "")
	wsDir := setupVolumesWorkspace(t, "", "test-rm-keep", fake)
	homeDir := seedHomeDir(t, wsDir, "test-rm-keep")

	out, err := executeCommand(newRmCommand(wsDir), "-f")
	if err != nil {
		t.Fatalf("ws rm failed: %v\n%s", err, out)
	}
	if _, statErr := os.Stat(filepath.Join(homeDir, "marker.txt")); statErr != nil {
		t.Fatalf("home data must survive ws rm: %v", statErr)
	}
	if !strings.Contains(out, "kept at "+homeDir) || !strings.Contains(out, "ws rm --volumes") {
		t.Fatalf("expected kept-data notice naming the path and the deletion flag, got:\n%s", out)
	}
}

// ws rm --volumes deletes the directory (non-TTY: the flag is the consent).
func TestRmVolumesFlagDeletesDir(t *testing.T) {
	fake := fakeVolumeRuntime(t, "test-rm-purge", "")
	wsDir := setupVolumesWorkspace(t, "", "test-rm-purge", fake)
	homeDir := seedHomeDir(t, wsDir, "test-rm-purge")

	out, err := executeCommand(newRmCommand(wsDir), "-f", "--volumes")
	if err != nil {
		t.Fatalf("ws rm --volumes failed: %v\n%s", err, out)
	}
	if _, statErr := os.Stat(homeDir); !os.IsNotExist(statErr) {
		t.Fatalf("home volume directory must be deleted, stat err: %v", statErr)
	}
	if !strings.Contains(out, "Permanently deleting") || !strings.Contains(out, homeDir) {
		t.Fatalf("expected permanent-deletion warning naming the path, got:\n%s", out)
	}
}

// Engine-mode homes get the same contract: kept by default with a hint,
// deleted with the flag via the engine.
func TestRmEngineVolumeKeptAndPurged(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "data.txt"), []byte("v"), 0644); err != nil {
		t.Fatal(err)
	}
	fake := fakeVolumeRuntime(t, "test-rm-eng", src)
	wsDir := setupVolumesWorkspace(t, "home_volume = \"engine\"\n", "test-rm-eng", fake)

	out, err := executeCommand(newRmCommand(wsDir), "-f")
	if err != nil {
		t.Fatalf("ws rm failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "test-rm-eng-home kept") {
		t.Fatalf("expected engine volume kept hint, got:\n%s", out)
	}

	out, err = executeCommand(newRmCommand(wsDir), "-f", "--volumes")
	if err != nil {
		t.Fatalf("ws rm --volumes failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Deleted home volume test-rm-eng-home") {
		t.Fatalf("expected engine volume deletion, got:\n%s", out)
	}
}

// The first run in dir mode migrates a legacy engine named volume into the
// workspace directory and removes the engine copy.
func TestEnsureHomeVolumeDirMigratesLegacyVolume(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("migrated"), 0644); err != nil {
		t.Fatal(err)
	}
	fake := fakeVolumeRuntime(t, "test-mig", src)
	wsDir := setupVolumesWorkspace(t, "", "test-mig", fake)

	prof, host, err := resolveContext(wsDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureHomeVolumeDir(wsDir, prof, host); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(wsDir, ".ws", "volumes", "test-mig-home", "keep.txt")
	data, rErr := os.ReadFile(marker)
	if rErr != nil {
		t.Fatalf("migrated data missing: %v", rErr)
	}
	if string(data) != "migrated" {
		t.Fatalf("migrated content = %q", string(data))
	}
	if runtime.VolumeExists(host.RuntimeBin, host.RuntimeName, "test-mig-home") {
		t.Fatal("legacy engine volume must be removed after a successful migration")
	}

	// Idempotent: a second preparation run is a no-op.
	if err := ensureHomeVolumeDir(wsDir, prof, host); err != nil {
		t.Fatalf("second ensureHomeVolumeDir run failed: %v", err)
	}
}

// Two copies of the home data (engine volume + non-empty directory) must
// stop the run instead of guessing which one is real.
func TestEnsureHomeVolumeDirRejectsAmbiguousState(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "engine.txt"), []byte("e"), 0644); err != nil {
		t.Fatal(err)
	}
	fake := fakeVolumeRuntime(t, "test-amb", src)
	wsDir := setupVolumesWorkspace(t, "", "test-amb", fake)
	seedHomeDir(t, wsDir, "test-amb")

	prof, host, err := resolveContext(wsDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = ensureHomeVolumeDir(wsDir, prof, host)
	if err == nil || !strings.Contains(err.Error(), "two places") {
		t.Fatalf("expected ambiguous-state failure, got: %v", err)
	}
}

// Engine mode and non-isolated homes prepare nothing.
func TestEnsureHomeVolumeDirNoOps(t *testing.T) {
	fake := fakeVolumeRuntime(t, "test-noop", "")
	wsDir := setupVolumesWorkspace(t, "home_volume = \"engine\"\n", "test-noop", fake)
	prof, host, err := resolveContext(wsDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureHomeVolumeDir(wsDir, prof, host); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(filepath.Join(wsDir, ".ws", "volumes")); !os.IsNotExist(statErr) {
		t.Fatal("engine mode must not create a volumes directory")
	}

	// home_mode = host has no home volume at all.
	prof.HomeMode = "host"
	if err := ensureHomeVolumeDir(wsDir, prof, host); err != nil {
		t.Fatal(err)
	}
}

// The runtime helper HomeVolumePath answers with the directory in dir mode
// and the engine mountpoint otherwise.
func TestHomeVolumePathHelpers(t *testing.T) {
	dirProf := &config.ResolvedProfile{HomeMode: "isolated", HomeVolume: "/w/.ws/volumes", ContainerName: "c"}
	if got, want := runtime.HomeVolumePath(nil, dirProf), "/w/.ws/volumes/c-home"; got != want {
		t.Fatalf("HomeVolumePath dir mode = %q, want %q", got, want)
	}
	hostProf := &config.ResolvedProfile{HomeMode: "host"}
	if got := runtime.HomeVolumePath(nil, hostProf); got != "" {
		t.Fatalf("HomeVolumePath host mode = %q, want \"\"", got)
	}
}
