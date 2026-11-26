package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/config"
	"ws/internal/qemu"
)

// TestRunArgsPerPlatformCapabilities pins the per-GOOS capability contract
// of the shipped podman module — the assertion that would have caught the
// darwin keep-id drift under a linux act run: on darwin the user mapping
// falls back to --user <uid>:<gid>; on linux keep-id applies.
func TestRunArgsPerPlatformCapabilities(t *testing.T) {
	prevGOOS := hostGOOS
	prevRoots := sharedRootsOverride
	t.Cleanup(func() { hostGOOS = prevGOOS; sharedRootsOverride = prevRoots })

	// RuntimeBin is only carried in HostInfo here (never executed), so a
	// plain path avoids the testenv import cycle with this package.
	stubBin := filepath.Join(t.TempDir(), "stub-runtime.test")
	if err := os.WriteFile(stubBin, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	host := &HostInfo{
		UID: "1000", GID: "1000", Username: "dev", HomeDir: "/home/dev",
		XdgRuntimeDir: "/run/user/1000",
		RuntimeName:   "podman", RuntimeBin: stubBin,
	}
	prof, err := config.DefaultConfig().Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	ctx := &RunContext{WorkspaceRoot: "/Users/dev/proj", Profile: prof, Host: host, ImageTag: "t:latest"}

	// The darwin leg pins BOTH darwin conditions (capability overrides
	// and the VM shared roots), so it passes under any ambient state.
	hostGOOS = "darwin"
	sharedRootsOverride = func() []string { return []string{"/Users", "/private", "/var/folders"} }
	args, err := BuildRunArgs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	darwin := strings.Join(args, " ")
	if !strings.Contains(darwin, "--userns=keep-id") || strings.Contains(darwin, "--user 1000:1000") {
		t.Fatalf("darwin podman must use the same keep-id root-start flow as linux, got: %s", darwin)
	}

	hostGOOS = "linux"
	sharedRootsOverride = func() []string { return nil }
	args, err = BuildRunArgs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	linux := strings.Join(args, " ")
	if !strings.Contains(linux, "--userns=keep-id") || strings.Contains(linux, "--user 1000:1000") {
		t.Fatalf("linux podman must use keep-id, got: %s", linux)
	}
}

// TestPlatformFor pins the foreign-arch pinning rule: native profiles never
// pin (the engine resolves correctly), explicit foreign arches pin their
// standard OCI platform, and aliases normalize. This is what makes arch = "x86_64"
// select real amd64 bits on a multi-arch image.
func TestPlatformFor(t *testing.T) {
	cases := []struct {
		arch string
		want string
	}{
		{"native", ""},
		{"x86_64", "linux/amd64"},
		{"amd64", "linux/amd64"},
		{"aarch64", "linux/arm64"},
		{"arm64", "linux/arm64"},
		{"riscv64", "linux/riscv64"},
		{"armhf", "linux/arm/v7"},
		{"x86", "linux/386"},
	}
	hostArch := qemu.HostArch()
	hostPlatform := "linux/" + qemu.OCIArch(hostArch)
	for _, c := range cases {
		want := c.want
		// A case whose arch equals the running host's is native and must
		// NOT pin — the expectation flips with the test host.
		if want == hostPlatform {
			want = ""
		}
		if got := PlatformFor(&config.ResolvedProfile{Arch: c.arch}); got != want {
			t.Errorf("arch %s (host %s): PlatformFor = %q, want %q", c.arch, hostArch, got, want)
		}
	}
}
