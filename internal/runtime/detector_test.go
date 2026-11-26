package runtime

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDetectorPriorityAndPlatforms(t *testing.T) {
	t.Setenv("WS_RUNTIME_BIN", "")
	t.Setenv("WS_RUNTIME", "")
	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "spod"), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		if runtime.GOOS == "linux" {
			t.Chdir(dir)
		}
	}
	// Linux auto selects embedded spod even if other engines are installed.
	bin, name, _, err := Resolve("", "auto")
	if runtime.GOOS == "linux" {
		if err != nil {
			t.Fatalf("expected auto runtime detection on Linux to succeed, got: %v", err)
		}
		if name == "" || bin == "" {
			t.Fatalf("expected non-empty runtime name and binary on Linux, got name=%q, bin=%q", name, bin)
		}
		if name != "spod" || !isSelfBinary(bin) {
			t.Errorf("expected embedded spod, got %q (%s)", name, bin)
		}
		bin, name, _, err := Resolve("", "spod")
		if err != nil || name != "spod" || !isSelfBinary(bin) {
			t.Fatalf("bare spod must use the embedded engine even beside a spod executable: %q %q %v", bin, name, err)
		}
	}
}

func TestExplicitRuntimeUnavailableDoesNotFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("WS_RUNTIME_BIN", "")
	t.Setenv("WS_RUNTIME", "")
	for _, preferred := range []string{"podman", "docker", "nerdctl", "missing-engine", filepath.Join(dir, "spod"), "spod:" + filepath.Join(dir, "missing"), Preference("", "spod")} {
		t.Run(preferred, func(t *testing.T) {
			bin, name, _, err := Resolve("", preferred)
			if err == nil || bin != "" || name != "" {
				t.Fatalf("unavailable override must not fall back: bin=%q name=%q err=%v", bin, name, err)
			}
		})
	}
	for _, env := range []string{"WS_RUNTIME", "WS_RUNTIME_BIN"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "missing-engine")
			if _, _, _, err := Resolve("", "auto"); err == nil {
				t.Fatal("unavailable environment override must not fall back")
			}
		})
	}
	t.Setenv("WS_RUNTIME_BIN", "spod")
	if _, _, _, err := Resolve("", "auto"); err == nil {
		t.Fatal("explicit spod binary override must not select the embedded engine when PATH has no spod")
	}
}

func TestSpodExternalPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable fixture")
	}
	bin := filepath.Join(t.TempDir(), "engine-wrapper")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'spod test'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, preferred := range []string{bin, "spod:" + bin} {
		got, name, _, err := Resolve("", preferred)
		if err != nil || got != bin || name != "spod" {
			t.Fatalf("external spod override: got %q %q %v", got, name, err)
		}
	}
	t.Setenv("WS_RUNTIME", "spod")
	t.Setenv("WS_RUNTIME_BIN", bin)
	for _, preferred := range []string{"auto", Preference("spod", bin)} {
		got, name, _, err := Resolve("", preferred)
		if err != nil || got != bin || name != "spod" {
			t.Fatalf("spod dialect must survive binary override: got %q %q %v", got, name, err)
		}
	}
	if err := os.Chmod(bin, 0644); err != nil {
		t.Fatal(err)
	}
	for _, preferred := range []string{bin, "spod:" + bin} {
		if _, _, _, err := Resolve("", preferred); err == nil {
			t.Fatalf("non-executable runtime should be rejected: %s", preferred)
		}
	}
}

func TestDetectorHostCapabilities(t *testing.T) {
	host, err := DetectHost("auto")
	if runtime.GOOS == "linux" && err != nil {
		t.Fatalf("unexpected error detecting host: %v", err)
	}
	if host != nil {
		if host.Username == "" {
			t.Errorf("expected non-empty username")
		}
		if host.HomeDir == "" {
			t.Errorf("expected non-empty home directory")
		}
		if host.RuntimeName == "" {
			t.Errorf("expected non-empty runtime name")
		}
	}
}

func TestDetectorCustomRuntime(t *testing.T) {
	// Test legacy <id>:<path> syntax
	bin, name, _, err := Resolve("", "podman:/bin/sh")
	if err != nil {
		t.Fatalf("unexpected error resolving <id>:<path>: %v", err)
	}
	if name != "podman" {
		t.Errorf("expected runtime 'podman', got %q", name)
	}
	if bin != "/bin/sh" {
		t.Errorf("expected binary '/bin/sh', got %q", bin)
	}

	// Test direct file path (unidentified binaries keep a non-empty name)
	bin2, name2, _, err := Resolve("", "/bin/sh")
	if err != nil {
		t.Fatalf("unexpected error resolving direct path: %v", err)
	}
	if bin2 != "/bin/sh" {
		t.Errorf("expected binary '/bin/sh', got %q", bin2)
	}
	if name2 == "" {
		t.Errorf("expected non-empty runtime name")
	}

	// Test WS_RUNTIME_BIN environment variable
	t.Setenv("WS_RUNTIME_BIN", "docker:/bin/sh")
	bin3, name3, _, err := Resolve("", "")
	if err != nil {
		t.Fatalf("unexpected error with WS_RUNTIME_BIN: %v", err)
	}
	if bin3 != "/bin/sh" || name3 != "docker" {
		t.Errorf("expected /bin/sh docker, got %s %s", bin3, name3)
	}
}
