//go:build darwin

package runtime

import (
	"reflect"
	"strings"
	"testing"

	"ws/internal/runtimemod"
)

// Fixture matching the real shapes on this machine (podman 6.2.0,
// libkrun): `podman machine inspect` gives ConfigDir+Name, and the machine
// config JSON carries the Mounts array the hypervisor consumes.
const inspectFixture = `[{
  "Name": "podman-machine-default",
  "ConfigDir": {"Path": "/Users/thom/.config/containers/podman/machine/libkrun"},
  "State": "running"
}]`

const machineConfigFixture = `{"Name":"podman-machine-default","Mounts":[
  {"OriginalInput":"","ReadOnly":false,"Source":"/Users","Tag":"a2a0ee2c","Target":"/Users","Type":"virtiofs","VSockNumber":null},
  {"OriginalInput":"","ReadOnly":false,"Source":"/private","Tag":"71708eb2","Target":"/private","Type":"virtiofs","VSockNumber":null},
  {"OriginalInput":"","ReadOnly":false,"Source":"/var/folders","Tag":"a0bb3a2c","Target":"/var/folders","Type":"virtiofs","VSockNumber":null},
  {"OriginalInput":"","ReadOnly":false,"Source":"/Users/thom/.config/containers","Tag":"9ddeaea5","Target":"/etc/containers","Type":"virtiofs","VSockNumber":null},
  {"OriginalInput":"","ReadOnly":false,"Source":"/Volumes/Data","Tag":"b587cc59","Target":"/Volumes/Data","Type":"virtiofs","VSockNumber":null}
]}`

func TestMachineConfigPath(t *testing.T) {
	p, err := machineConfigPath([]byte(inspectFixture))
	if err != nil {
		t.Fatalf("fixture must parse: %v", err)
	}
	want := "/Users/thom/.config/containers/podman/machine/libkrun/podman-machine-default.json"
	if p != want {
		t.Fatalf("config path = %q, want %q", p, want)
	}
	for name, out := range map[string]string{
		"no machine":   `[]`,
		"bad json":     `{`,
		"no name":      `[{"ConfigDir":{"Path":"/x"}}]`,
		"no confidir":  `[{"Name":"m"}]`,
		"empty output": ``,
	} {
		if _, err := machineConfigPath([]byte(out)); err == nil {
			t.Fatalf("%s: expected error, got nil", name)
		}
	}
}

func TestShareSourcesFromConfig(t *testing.T) {
	roots, err := shareSourcesFromConfig([]byte(machineConfigFixture))
	if err != nil {
		t.Fatalf("fixture must parse: %v", err)
	}
	want := []string{"/Users", "/private", "/var/folders", "/Users/thom/.config/containers", "/Volumes/Data"}
	if !reflect.DeepEqual(roots, want) {
		t.Fatalf("roots = %v, want %v", roots, want)
	}
	if _, err := shareSourcesFromConfig([]byte(`{"Mounts":[]}`)); err == nil {
		t.Fatal("empty Mounts must be an error (fall back to defaults)")
	}
}

func TestResolveSharedRoots(t *testing.T) {
	prev := machineShareRoots
	t.Cleanup(func() { machineShareRoots = prev })

	t.Run("machine shares win", func(t *testing.T) {
		machineShareRoots = func() ([]string, error) {
			return []string{"/Users", "/Volumes/Data"}, nil
		}
		got := resolveSharedRoots()
		if !reflect.DeepEqual(got, []string{"/Users", "/Volumes/Data"}) {
			t.Fatalf("resolveSharedRoots = %v, want machine shares", got)
		}
	})
	t.Run("detection failure falls back to defaults", func(t *testing.T) {
		machineShareRoots = func() ([]string, error) { return nil, errBoom }
		if got := resolveSharedRoots(); !reflect.DeepEqual(got, defaultSharedRoots) {
			t.Fatalf("resolveSharedRoots = %v, want defaults %v", got, defaultSharedRoots)
		}
	})
	t.Run("empty result falls back to defaults", func(t *testing.T) {
		machineShareRoots = func() ([]string, error) { return nil, nil }
		if got := resolveSharedRoots(); !reflect.DeepEqual(got, defaultSharedRoots) {
			t.Fatalf("resolveSharedRoots = %v, want defaults %v", got, defaultSharedRoots)
		}
	})
}

// platformSharedRoots caches its first resolution for the process
// lifetime; a later seam change must not leak in.
func TestPlatformSharedRootsCachesFirstResolution(t *testing.T) {
	got := platformSharedRoots() // ambient resolution (cached already or now)
	machineShareRootsPrev := machineShareRoots
	machineShareRoots = func() ([]string, error) { return []string{"/definitely/not/it"}, nil }
	again := platformSharedRoots()
	machineShareRoots = machineShareRootsPrev
	if !reflect.DeepEqual(got, again) {
		t.Fatalf("platformSharedRoots must be cached: first=%v second=%v", got, again)
	}
}

func TestShareableFSGate(t *testing.T) {
	prevRoots := sharedRootsOverride
	prevFS := fsTypeOf
	t.Cleanup(func() { sharedRootsOverride = prevRoots; fsTypeOf = prevFS })

	sharedRootsOverride = func() []string { return []string{"/Volumes"} }
	fsTypeOf = func(path string) (string, error) {
		if strings.HasPrefix(path, "/Volumes/USB") {
			return "exfat", nil
		}
		return "apfs", nil
	}

	if err := checkBindVisible("/Volumes/Data/proj"); err != nil {
		t.Fatalf("APFS path under a share must pass: %v", err)
	}
	err := checkBindVisible("/Volumes/USBStick/proj")
	if err == nil || !strings.Contains(err.Error(), "/Volumes/USBStick/proj") || !strings.Contains(err.Error(), "FAT") {
		t.Fatalf("exFAT path must fail naming the path and filesystem: %v", err)
	}

	// FAT fires even when the path is outside every share: no share can
	// fix it, so the share-roots remedy must not mask it.
	sharedRootsOverride = func() []string { return []string{"/Users"} }
	err = checkBindVisible("/Volumes/USBStick/proj")
	if err == nil || !strings.Contains(err.Error(), "FAT") {
		t.Fatalf("exFAT outside shares must still report the FAT cause: %v", err)
	}
	sharedRootsOverride = func() []string { return []string{"/Volumes"} }

	// The share-roots gate still fires for paths outside every share,
	// with the add-a-share remedy.
	err = checkBindVisible("/opt/secret-project")
	if err == nil || !strings.Contains(err.Error(), "shared folders") || !strings.Contains(err.Error(), "machine init --volume") {
		t.Fatalf("path outside shares must fail with the share remedy: %v", err)
	}

	// Native-style (no roots): no gating at all, filesystem included.
	sharedRootsOverride = func() []string { return nil }
	if err := checkBindVisible("/Volumes/USBStick/proj"); err != nil {
		t.Fatalf("no shares => any path bindable: %v", err)
	}
}

func TestPlatformShareableFS(t *testing.T) {
	prev := fsTypeOf
	t.Cleanup(func() { fsTypeOf = prev })

	fsTypeOf = func(string) (string, error) { return "msdos", nil }
	if err := platformShareableFS("/Volumes/EFI"); err == nil || !strings.Contains(err.Error(), "FAT") {
		t.Fatalf("FAT32 must be rejected: %v", err)
	}
	fsTypeOf = func(string) (string, error) { return "apfs", nil }
	if err := platformShareableFS("/Users/thom"); err != nil {
		t.Fatalf("APFS must pass: %v", err)
	}
	// Unresolvable statfs: not our error to report.
	fsTypeOf = func(string) (string, error) { return "", errBoom }
	if err := platformShareableFS("/gone"); err != nil {
		t.Fatalf("statfs failure must pass through: %v", err)
	}
}

type constErr string

func (e constErr) Error() string { return string(e) }

const errBoom = constErr("boom")

func TestConfigureShareProbe(t *testing.T) {
	prev := shareProbeBin
	t.Cleanup(func() { shareProbeBin = prev })
	shareProbeBin = ""

	ConfigureShareProbe(nil)
	ConfigureShareProbe(&HostInfo{}) // no module definition
	if shareProbeBin != "" {
		t.Fatalf("nil host / nil Def must not arm the probe: %q", shareProbeBin)
	}
	ConfigureShareProbe(&HostInfo{
		RuntimeBin: "/opt/bin/eng",
		Def:        &runtimemod.Definition{Connection: runtimemod.ConnectionSpec{Reachability: "daemon"}},
	})
	if shareProbeBin != "" {
		t.Fatalf("daemon-style engines keep stock roots: %q", shareProbeBin)
	}
	ConfigureShareProbe(&HostInfo{
		RuntimeBin: "/opt/bin/eng",
		Def:        &runtimemod.Definition{Connection: runtimemod.ConnectionSpec{Reachability: "machine"}},
	})
	if shareProbeBin != "/opt/bin/eng" {
		t.Fatalf("machine-backed engines arm the probe: %q", shareProbeBin)
	}
}
