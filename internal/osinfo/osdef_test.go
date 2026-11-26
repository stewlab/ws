package osinfo

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"ws/internal/template"
)

// archExemplar matches the OS module schema (epic §3.2) for the arch OS.
const archExemplar = `
id = "arch"
name = "Arch Linux"
description = "Rolling-release Arch with base-devel toolchain"
base_image = "docker.io/archlinux/archlinux:base-devel-20261026.0.616606"
package_manager = "pacman"
default_shell = "/usr/bin/fish"
default_terminal = "kitty"
gui_modes = ["none", "sway", "labwc", "cage", "direct", "x11"]
supports_nested = true
arches = ["amd64", "arm64"]

[install]
command = ["pacman", "-Syu", "--noconfirm", "{packages}"]

[upgrade]
command = ["pacman", "-Syu", "--noconfirm"]

[clean]
command = ["paccache", "-rk1"]
`

func setOSBuiltinFS(t *testing.T, f fs.FS) {
	t.Helper()
	old := template.TemplateFS
	template.SetFS(f)
	t.Cleanup(func() { template.SetFS(old) })
}

func TestParseOSDefArchExemplar(t *testing.T) {
	d, err := ParseOSDef([]byte(archExemplar), "arch")
	if err != nil {
		t.Fatalf("ParseOSDef: %v", err)
	}
	if d.ID != "arch" || d.PackageManager != "pacman" || !d.SupportsNested {
		t.Fatalf("unexpected fields: %+v", d)
	}
	if got := d.Install.Command; len(got) != 4 || got[0] != "pacman" || got[3] != "{packages}" {
		t.Errorf("install command = %v", got)
	}
	if got := d.Upgrade.Command; len(got) != 3 {
		t.Errorf("upgrade command = %v", got)
	}
	if d.Clean == nil || len(d.Clean.Command) != 2 {
		t.Errorf("clean command = %+v", d.Clean)
	}
}

func TestParseOSDefDefaultsNameToID(t *testing.T) {
	d, err := ParseOSDef([]byte("id = \"tiny\"\nbase_image = \"docker.io/library/alpine\"\npackage_manager = \"apk\"\n[install]\ncommand = [\"apk\", \"add\"]\n[upgrade]\ncommand = [\"apk\", \"upgrade\"]\n"), "tiny")
	if err != nil {
		t.Fatalf("ParseOSDef: %v", err)
	}
	if d.Name != "tiny" {
		t.Errorf("name = %q, want id fallback", d.Name)
	}
}

func TestParseOSDefIDDirnameMismatch(t *testing.T) {
	_, err := ParseOSDef([]byte("id = \"other\"\n"), "arch")
	if err == nil || !strings.Contains(err.Error(), "must match its directory name") {
		t.Fatalf("expected mismatch error, got %v", err)
	}
}

func TestParseOSDefMissingUpgrade(t *testing.T) {
	_, err := ParseOSDef([]byte("id = \"arch\"\nbase_image = \"x\"\npackage_manager = \"pacman\"\n[install]\ncommand = [\"pacman\"]\n"), "arch")
	if err == nil || !strings.Contains(err.Error(), "[upgrade] command is required") {
		t.Fatalf("expected missing-upgrade error, got %v", err)
	}
}

func TestParseOSDefInvalidGuiMode(t *testing.T) {
	data := strings.Replace(archExemplar, "gui_modes = [\"none\", \"sway\", \"labwc\", \"cage\", \"direct\", \"x11\"]", "gui_modes = [\"gnome\"]", 1)
	_, err := ParseOSDef([]byte(data), "arch")
	if err == nil || !strings.Contains(err.Error(), "invalid gui_mode \"gnome\"") {
		t.Fatalf("expected gui_mode error, got %v", err)
	}
}

func TestDiscoverOSPrecedence(t *testing.T) {
	builtin := fstest.MapFS{
		"templates/images/os/arch/os.toml": &fstest.MapFile{Data: []byte(strings.Replace(archExemplar, "name = \"Arch Linux\"", "name = \"BuiltinArch\"", 1))},
	}
	workspace := fstest.MapFS{
		"os/tiny/os.toml": &fstest.MapFile{Data: []byte("id = \"tiny\"\nbase_image = \"docker.io/library/alpine\"\npackage_manager = \"apk\"\n[install]\ncommand = [\"apk\", \"add\"]\n[upgrade]\ncommand = [\"apk\", \"upgrade\"]\n")},
		"os/arch/os.toml": &fstest.MapFile{Data: []byte(strings.Replace(archExemplar, "name = \"Arch Linux\"", "name = \"WsArch\"", 1))},
	}
	setOSBuiltinFS(t, builtin)

	layers := []osLayer{
		{fsys: builtin, dir: "templates/images/os", source: "builtin"},
		{fsys: workspace, dir: "os", source: "workspace"},
	}
	defs, err := discoverOSFrom(layers)
	if err != nil {
		t.Fatalf("discoverOSFrom: %v", err)
	}
	if defs["arch"].Name != "WsArch" || defs["arch"].Source != "workspace" {
		t.Fatalf("workspace arch must win: %+v", defs["arch"])
	}
	if defs["tiny"].Source != "workspace" || defs["tiny"].PackageManager != "apk" {
		t.Fatalf("custom OS missing: %+v", defs["tiny"])
	}
}

func TestDiscoverOSErrorNamesFile(t *testing.T) {
	broken := fstest.MapFS{
		"os/broken/os.toml": &fstest.MapFile{Data: []byte("id = [broken\n")},
	}
	_, err := discoverOSFrom([]osLayer{{fsys: broken, dir: "os", source: "workspace"}})
	if err == nil || !strings.Contains(err.Error(), ".ws/container/os/broken/os.toml") {
		t.Fatalf("expected error naming the file, got %v", err)
	}
}
