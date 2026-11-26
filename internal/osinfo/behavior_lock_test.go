package osinfo

import (
	"strings"
	"testing"
)

// TestShippedOSBehaviorLock pins the five shipped OS definitions' exact
// field values and upgrade argv. It was written against the original Go
// registry and must pass UNCHANGED after the swap to os.toml discovery —
// proving the swap is behavior-identical.
func TestShippedOSBehaviorLock(t *testing.T) {
	cases := []struct {
		id          string
		name        string
		baseImage   string
		pkgManager  string
		shell       string
		terminal    string
		guiModes    []string
		nested      bool
		arches      []string
		upgradeTail string
	}{
		{"arch", "Arch Linux", "docker.io/archlinux/archlinux:base-devel-20261026.0.616606", "pacman", "/usr/bin/fish", "kitty",
			[]string{"sway", "labwc", "cage", "direct", "none"}, true, []string{"x86_64", "aarch64", "riscv64"}, "paru -Syu --noconfirm --aur; fi)"},
		{"ubuntu", "Ubuntu 24.04 LTS", "docker.io/library/ubuntu:24.04", "apt", "/bin/bash", "kitty",
			[]string{"sway", "labwc", "cage", "direct", "none"}, true, []string{"x86_64", "aarch64", "armhf", "riscv64", "ppc64le", "s390x"}, "DEBIAN_FRONTEND=noninteractive apt-get upgrade -y"},
		{"fedora", "Fedora 41", "registry.fedoraproject.org/fedora:41", "dnf", "/bin/bash", "kitty",
			[]string{"sway", "labwc", "cage", "direct", "none"}, true, []string{"x86_64", "aarch64", "ppc64le", "s390x"}, "sudo dnf upgrade -y"},
		{"alpine", "Alpine Linux 3.20", "docker.io/library/alpine:3.20", "apk", "/bin/sh", "kitty",
			[]string{"sway", "cage", "direct", "none"}, false, []string{"x86_64", "aarch64", "armv7", "riscv64", "x86", "ppc64le", "s390x"}, "sudo apk upgrade --no-cache"},
		{"freebsd", "FreeBSD 14.2", "docker.io/library/freebsd:14.2", "pkg", "/bin/sh", "",
			[]string{"none"}, false, []string{"x86_64", "aarch64", "riscv64"}, "sudo pkg update && sudo pkg upgrade -y"},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			d, err := Get(tc.id)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if d.Name != tc.name || d.BaseImage != tc.baseImage || d.PackageManager != tc.pkgManager ||
				d.DefaultShell != tc.shell || d.DefaultTerminal != tc.terminal || d.SupportsNested != tc.nested {
				t.Fatalf("field drift: %+v", d)
			}
			if !guiModesEqual(d.SupportedGuiModes, tc.guiModes) {
				t.Fatalf("gui modes drift: %v", d.SupportedGuiModes)
			}
			if !guiModesEqual(d.SupportedArches, tc.arches) {
				t.Fatalf("arches drift: %v", d.SupportedArches)
			}
			up := d.UpgradeCommand()
			if len(up) == 0 || !strings.HasSuffix(up[len(up)-1], tc.upgradeTail) {
				t.Fatalf("upgrade command drift: %v", up)
			}
			if !d.SupportsGuiMode(tc.guiModes[0]) {
				t.Fatalf("SupportsGuiMode(%q) = false", tc.guiModes[0])
			}
		})
	}
	// Standard order lock.
	got := []string{}
	for _, d := range List() {
		got = append(got, d.ID)
	}
	want := []string{"arch", "ubuntu", "fedora", "alpine", "freebsd"}
	if !guiModesEqual(got, want) {
		t.Fatalf("List order drift: %v", got)
	}
}

func guiModesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
