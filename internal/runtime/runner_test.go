package runtime

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestIsSelfBinary(t *testing.T) {
	testCases := []struct {
		input    string
		expected bool
	}{
		{"ws", true},
		{"./ws", true},
		{"/usr/local/bin/ws", false},
		{"/home/user/.local/bin/ws", false},
		{"/opt/bin/ws-spod", false},
		{"ws.exe", true},
		{"podman", false},
		{"/usr/bin/podman", false},
		{"docker", false},
		{"nerdctl", false},
	}

	for _, tc := range testCases {
		got := isSelfBinary(tc.input)
		if got != tc.expected {
			t.Errorf("isSelfBinary(%q) = %v; want %v", tc.input, got, tc.expected)
		}
	}
}

func TestRuntimeCmdArgs(t *testing.T) {
	// 1. Podman standard command
	cmdPodman := RuntimeCmd("/usr/bin/podman", "podman", "run", "-d", "--name", "test")
	if cmdPodman.Path != "/usr/bin/podman" {
		t.Errorf("expected path /usr/bin/podman, got %s", cmdPodman.Path)
	}
	if len(cmdPodman.Args) != 5 || cmdPodman.Args[1] != "run" {
		t.Errorf("unexpected podman args: %v", cmdPodman.Args)
	}

	// Embedded spod dispatches through the ws subcommand.
	cmdSpod := RuntimeCmd("ws", "spod", "run", "-d", "--name", "test")
	if len(cmdSpod.Args) != 6 || cmdSpod.Args[1] != "spod" || cmdSpod.Args[2] != "run" {
		t.Errorf("unexpected embedded spod args: %v", cmdSpod.Args)
	}
	for _, path := range []string{"/opt/bin/spod", "/opt/bin/ws-spod"} {
		cmd := RuntimeCmd(path, "spod", "image", "inspect", "alpine")
		if !reflect.DeepEqual(cmd.Args, []string{path, "image", "inspect", "alpine"}) {
			t.Errorf("external spod must not receive a ws subcommand: %v", cmd.Args)
		}
	}

	// 3. Nerdctl standard command
	cmdNerd := RuntimeCmd("/usr/bin/nerdctl", "nerdctl", "ps", "-a")
	if len(cmdNerd.Args) != 3 || cmdNerd.Args[1] != "ps" {
		t.Errorf("unexpected nerdctl args: %v", cmdNerd.Args)
	}

}

// When spod needs a base image (no Containerfile) that the user's podman
// storage has, BuildOrPullImage imports via `spod import-oci` instead of
// pulling.
// The bridge is exercised against fake binaries so the test does not
// depend on host engine state.
func TestBuildOrPullImageImportsFromPodman(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixtures require a POSIX host")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "ws-spod")
	argsFile := filepath.Join(dir, "args")
	t.Setenv("WS_RUNTIME_TEST_ARGS", argsFile)
	spodScript := `#!/bin/sh
printf '%s\n' "$@" > "$WS_RUNTIME_TEST_ARGS"
`
	if err := os.WriteFile(bin, []byte(spodScript), 0755); err != nil {
		t.Fatal(err)
	}
	fakePodman := filepath.Join(dir, "podman")
	podmanScript := `#!/bin/sh
case "$1" in
	image) exit 0 ;;
	save) cat "$0.fixture"; exit 0 ;;
esac
exit 1
`
	if err := os.WriteFile(fakePodman, []byte(podmanScript), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fakePodman+".fixture", []byte("fake-oci-archive"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := BuildOrPullImage(bin, "spod", "", ".", "custom:latest", "alpine:latest"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 || lines[0] != "import-oci" || lines[1] != "alpine:latest" {
		t.Fatalf("expected import-oci dispatch, got %q", data)
	}
	// The bridge deletes its temporary archive on return; the recorded
	// path shape is what the dispatch contract guarantees.
	if base := filepath.Base(lines[2]); !strings.HasPrefix(base, "ws-import-") || filepath.Ext(base) != ".tar" {
		t.Fatalf("unexpected archive argument: %q", lines[2])
	}
}

func TestSpodImageContainerAndVolumeDispatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX host")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "ws-spod")
	argsFile := filepath.Join(dir, "args")
	t.Setenv("WS_RUNTIME_TEST_ARGS", argsFile)
	script := `#!/bin/sh
	printf '%s\n' "$@" > "$WS_RUNTIME_TEST_ARGS"
	case "$1" in
	inspect) printf 'running|[/bin/sh -c sleep 3600]|alpine:latest\n' ;;
	volume) printf 'home|local|/engine-selected-root/volumes/home/_data\n' ;;
	esac
	`
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	checkArgs := func(want string) {
		t.Helper()
		data, err := os.ReadFile(argsFile)
		if err != nil || strings.TrimSpace(string(data)) != want {
			t.Fatalf("runtime args = %q, err=%v; want %q", data, err, want)
		}
	}
	if !ImageExists(bin, "spod", "alpine:latest") {
		t.Fatal("expected image inspection to succeed")
	}
	checkArgs("inspect\n-t\nimage\nalpine:latest")
	// An image no engine on the machine can have: the bridge skips every
	// external source and the dispatch falls through to a pull.
	if err := BuildOrPullImage(bin, "spod", "", ".", "custom:latest", "registry.invalid/missing/base:1"); err != nil {
		t.Fatal(err)
	}
	checkArgs("pull\nregistry.invalid/missing/base:1")
	// With a Containerfile, spod builds like any other runtime.
	if err := BuildOrPullImage(bin, "spod", "Containerfile", "ctx", "custom:latest", "registry.invalid/missing/base:1"); err != nil {
		t.Fatal(err)
	}
	checkArgs("build\n-t\ncustom:latest\n-f\nContainerfile\nctx")
	st, err := InspectContainer(bin, "spod", "test")
	if err != nil || !st.Running || st.NeedsRecreate || st.Image != "alpine:latest" {
		t.Fatalf("unexpected container inspection: %+v, %v", st, err)
	}
	checkArgs("inspect\n--format\n{{.Status}}|{{.Entrypoint}}|{{.Image}}\ntest")
	volumes, err := ListVolumes(bin, "spod")
	if err != nil || len(volumes) != 1 || volumes[0].Mountpoint != "/engine-selected-root/volumes/home/_data" {
		t.Fatalf("expected engine-selected volume storage, got %+v, %v", volumes, err)
	}
	checkArgs("volume\nls\n--format\n{{.Name}}|{{.Driver}}|{{.Mountpoint}}")
}

func TestInspectContainerDistinctMissingFromErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX host")
	}
	dir := t.TempDir()

	// 1. Missing container produces not_found without error
	binMissing := filepath.Join(dir, "bin-missing")
	scriptMissing := `#!/bin/sh
echo "Error: no such container: missing-cnt" >&2
exit 1
`
	if err := os.WriteFile(binMissing, []byte(scriptMissing), 0755); err != nil {
		t.Fatal(err)
	}
	st, err := InspectContainer(binMissing, "podman", "missing-cnt")
	if err != nil {
		t.Fatalf("expected nil error for missing container, got: %v", err)
	}
	if st.Exists || st.Running || st.Status != "not_found" {
		t.Fatalf("expected not_found status, got: %+v", st)
	}

	// 2. Permission error produces an error, NOT not_found
	binPermErr := filepath.Join(dir, "bin-permerr")
	scriptPermErr := `#!/bin/sh
echo "Error: permission denied connecting to socket" >&2
exit 126
`
	if err := os.WriteFile(binPermErr, []byte(scriptPermErr), 0755); err != nil {
		t.Fatal(err)
	}
	_, err = InspectContainer(binPermErr, "podman", "some-cnt")
	if err == nil {
		t.Fatal("expected error for permission failure, got nil")
	}
	if !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected permission denied in error, got: %v", err)
	}

	// 3. Timeout produces an error
	binHang := filepath.Join(dir, "bin-hang")
	scriptHang := `#!/bin/sh
sleep 5
exit 0
`
	if err := os.WriteFile(binHang, []byte(scriptHang), 0755); err != nil {
		t.Fatal(err)
	}
	_, err = InspectContainer(binHang, "podman", "hang-cnt")
	if err == nil {
		t.Fatal("expected timeout error for hanging inspect, got nil")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timed out in error, got: %v", err)
	}
}

func TestInspectContainerUsesContainerSubcommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX host")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "podman")
	argsFile := filepath.Join(dir, "args")
	t.Setenv("WS_RUNTIME_TEST_ARGS", argsFile)

	// Simulate Podman resolving a same-named image when the bare `inspect`
	// verb finds no container. Only `container inspect` may report the
	// missing container; the bare verb must never be used for containers.
	script := `#!/bin/sh
printf '%s\n' "$@" > "$WS_RUNTIME_TEST_ARGS"
if [ "$1" = "container" ] && [ "$2" = "inspect" ]; then
	echo 'Error: no such container: ws-neo-dev' >&2
	exit 125
fi
printf 'running|[/bin/sleep infinity]|localhost/ws-neo-dev:latest\n'
`
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	st, err := InspectContainer(bin, "podman", "ws-neo-dev")
	if err != nil {
		t.Fatalf("expected nil error for missing container, got: %v", err)
	}
	if st.Exists || st.Running || st.Status != "not_found" {
		t.Fatalf("expected not_found status, got: %+v", st)
	}
	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "container\ninspect\n--format\n{{.State.Status}}|{{.Config.Cmd}}|{{.ImageName}}\nws-neo-dev"
	if got := strings.TrimSpace(string(data)); got != want {
		t.Fatalf("inspect argv = %q; want %q", got, want)
	}
}

func TestRemoveContainerWithoutForceDoesNotStopOrKill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX host")
	}
	dir := t.TempDir()
	logFile := filepath.Join(dir, "calls.log")

	binFake := filepath.Join(dir, "fake-runtime")
	script := `#!/bin/sh
echo "$@" >> "` + logFile + `"
if [ "$1" = "rm" ]; then
	exit 0
fi
exit 0
`
	if err := os.WriteFile(binFake, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	// Without force
	err := RemoveContainer(binFake, "podman", "test-cnt", false)
	if err != nil {
		t.Fatalf("RemoveContainer failed: %v", err)
	}
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "stop") || strings.HasPrefix(l, "kill") {
			t.Errorf("unexpected stop/kill command called without force: %q", l)
		}
	}
	if len(lines) != 1 || lines[0] != "rm test-cnt" {
		t.Errorf("expected only 'rm test-cnt', got: %v", lines)
	}
}
