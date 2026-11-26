package qemu

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNormalizeArch(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"arm64", "aarch64"},
		{"aarch64", "aarch64"},
		{"amd64", "x86_64"},
		{"x86_64", "x86_64"},
		{"riscv64", "riscv64"},
	}

	for _, tc := range tests {
		got := NormalizeArch(tc.input)
		if got != tc.expected {
			t.Errorf("NormalizeArch(%s) = %s; want %s", tc.input, got, tc.expected)
		}
	}
}

func TestQemuBinaryName(t *testing.T) {
	bin, err := QemuBinaryName("arm64")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bin != "qemu-aarch64-static" {
		t.Errorf("expected 'qemu-aarch64-static', got %s", bin)
	}

	_, err = QemuBinaryName("unknown_arch")
	if err == nil {
		t.Errorf("expected error for unknown arch, got nil")
	}
}

func TestNormalizeArchKeepNative(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"", ""},
		{"native", "native"},
		{" NATIVE ", "native"},
		{"arm64", "aarch64"},
		{"aarch64", "aarch64"},
		{"amd64", "x86_64"},
		{"x86_64", "x86_64"},
		{"riscv64", "riscv64"},
	}
	for _, tc := range tests {
		if got := NormalizeArchKeepNative(tc.input); got != tc.want {
			t.Errorf("NormalizeArchKeepNative(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestHostArchDetection(t *testing.T) {
	prev := hostGOARCH
	t.Cleanup(func() { hostGOARCH = prev })

	hostGOARCH = "amd64"
	if got := HostArch(); got != "x86_64" {
		t.Fatalf("HostArch() with amd64 = %q, want x86_64", got)
	}
	hostGOARCH = "arm64"
	if got := HostArch(); got != "aarch64" {
		t.Fatalf("HostArch() with arm64 = %q, want aarch64", got)
	}
}

func TestOCIArch(t *testing.T) {
	prev := hostGOARCH
	t.Cleanup(func() { hostGOARCH = prev })
	hostGOARCH = "arm64"

	tests := []struct {
		input string
		want  string
	}{
		{"x86_64", "amd64"},
		{"amd64", "amd64"},
		{"aarch64", "arm64"},
		{"arm64", "arm64"},
		{"armhf", "arm/v7"},
		{"armv7", "arm/v7"},
		{"x86", "386"},
		{"386", "386"},
		{"i386", "386"},
		{"i686", "386"},
		{"riscv64", "riscv64"},
		{"ppc64le", "ppc64le"},
		{"s390x", "s390x"},
		{"native", "arm64"},
		{"", "arm64"},
	}
	for _, tc := range tests {
		if got := OCIArch(tc.input); got != tc.want {
			t.Errorf("OCIArch(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestForeignArches(t *testing.T) {
	tests := []struct {
		host string
		want []string
	}{
		{"x86_64", []string{"aarch64", "riscv64"}},
		{"amd64", []string{"aarch64", "riscv64"}},
		{"aarch64", []string{"x86_64", "riscv64"}},
		{"arm64", []string{"x86_64", "riscv64"}},
		{"riscv64", []string{"x86_64", "aarch64"}},
	}
	for _, tc := range tests {
		got := ForeignArches(tc.host)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ForeignArches(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestDiscoverSysroots(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// Absent root directory yields nil, nil.
	got, err := DiscoverSysroots()
	if err != nil {
		t.Fatalf("DiscoverSysroots on missing dir: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 sysroots, got %v", got)
	}

	root, err := SysrootRootDir()
	if err != nil {
		t.Fatal(err)
	}
	readyDir := filepath.Join(root, "alpine-x86_64", "bin")
	if err := os.MkdirAll(readyDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(readyDir, "sh"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	notReadyDir := filepath.Join(root, "my-custom-os-riscv64")
	if err := os.MkdirAll(notReadyDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Non-matching directory and regular file should be ignored.
	if err := os.MkdirAll(filepath.Join(root, "invalid"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ubuntu-aarch64-file"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	got, err = DiscoverSysroots()
	if err != nil {
		t.Fatalf("DiscoverSysroots: %v", err)
	}
	want := []InstalledSysroot{
		{OS: "alpine", Arch: "x86_64", Path: filepath.Join(root, "alpine-x86_64"), Ready: true},
		{OS: "my-custom-os", Arch: "riscv64", Path: filepath.Join(root, "my-custom-os-riscv64"), Ready: false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DiscoverSysroots() = %+v, want %+v", got, want)
	}
}
