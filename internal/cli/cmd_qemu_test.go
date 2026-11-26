package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/qemu"
	"ws/internal/runtime"
)

func TestQemuCommand_StatusUsesHostArchAndConfiguredOS(t *testing.T) {
	setupTestTemplates(t)

	home := t.TempDir()
	t.Setenv("HOME", home)

	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}
	cfgContent := "version = \"1\"\ndefault_profile = \"default\"\n\n[defaults]\nos = \"fedora\"\n"
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(cfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Plant an additional sysroot for another OS (riscv64 is foreign on both
	// x86_64 and arm64 hosts) so DiscoverSysroots surfaces it.
	extraBin := filepath.Join(home, ".local", "share", "ws", "rootfs", "alpine-riscv64", "bin")
	if err := os.MkdirAll(extraBin, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extraBin, "sh"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}

	prevCfg := flagConfigPath
	prevProf := flagProfile
	flagConfigPath = ""
	flagProfile = ""
	t.Cleanup(func() {
		flagConfigPath = prevCfg
		flagProfile = prevProf
	})

	cmd := newQemuCommand(wsDir)
	out, err := executeCommand(cmd, "status")
	if err != nil {
		t.Fatalf("ws qemu status failed: %v", err)
	}

	hostArch := qemu.HostArch()
	if !strings.Contains(out, "Host architecture: "+hostArch+" (native)") {
		t.Errorf("expected host architecture line for %s, got:\n%s", hostArch, out)
	}
	if strings.Contains(out, "• "+hostArch+" (fedora):") {
		t.Errorf("host arch %s must not be listed as a foreign sysroot, got:\n%s", hostArch, out)
	}
	for _, arch := range qemu.ForeignArches(hostArch) {
		wantLine := "• " + arch + " (fedora):"
		if !strings.Contains(out, wantLine) {
			t.Errorf("expected foreign arch entry %q, got:\n%s", wantLine, out)
		}
	}
	if !strings.Contains(out, "• riscv64 (alpine) [additional]:") || !strings.Contains(out, "Installed & Ready") {
		t.Errorf("expected additional installed alpine-riscv64 sysroot, got:\n%s", out)
	}
}

func TestQemuCommand_SetupRootfsRejectsSpod(t *testing.T) {
	setupTestTemplates(t)

	home := t.TempDir()
	t.Setenv("HOME", home)
	wsDir := t.TempDir()

	prevCfg := flagConfigPath
	prevProf := flagProfile
	prevRt := flagRuntime
	prevNative := runtime.NativeSpodSupported
	flagConfigPath = ""
	flagProfile = ""
	flagRuntime = "spod"
	runtime.NativeSpodSupported = true
	t.Cleanup(func() {
		flagConfigPath = prevCfg
		flagProfile = prevProf
		flagRuntime = prevRt
		runtime.NativeSpodSupported = prevNative
	})

	cmd := newQemuCommand(wsDir)
	_, err := executeCommand(cmd, "setup-rootfs")
	if err == nil {
		t.Fatal("expected setup-rootfs to fail when runtime does not support multi_arch/foreign sysroots")
	}
	if !strings.Contains(err.Error(), "does not support foreign-arch sysroots") {
		t.Fatalf("expected multi_arch capability error, got: %v", err)
	}
}
