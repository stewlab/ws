//go:build darwin

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// defaultSharedRoots are the virtiofs shares a stock `podman machine init`
// creates on macOS. Apple container shares the same documented roots
// (VERIFY(w3)): paths outside them cannot be bind-mounted into the guest.
var defaultSharedRoots = []string{"/Users", "/private", "/var/folders"}

// machineShareRoots discovers the virtiofs share sources of the active
// engine machine (probe binary from the runtime module definition, see
// ConfigureShareProbe): `<bin> machine inspect` names the machine's config
// dir, and the machine config JSON inside it carries the Mounts array —
// the same file the hypervisor consumes at start, so shares added at init
// (`machine init --volume src:target`) or by editing the config are
// honored. Test seam; production impl execs the probe binary.
var machineShareRoots = func() ([]string, error) {
	if shareProbeBin == "" {
		return nil, errors.New("no machine-backed engine configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, shareProbeBin, "machine", "inspect").Output()
	if err != nil {
		return nil, err
	}
	cfgPath, err := machineConfigPath(out)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, err
	}
	return shareSourcesFromConfig(data)
}

// machineConfigPath extracts the active machine's config JSON path from
// `podman machine inspect` output (first machine = the default).
func machineConfigPath(inspectOut []byte) (string, error) {
	var machines []struct {
		Name      string `json:"Name"`
		ConfigDir struct {
			Path string `json:"Path"`
		} `json:"ConfigDir"`
	}
	if err := json.Unmarshal(inspectOut, &machines); err != nil {
		return "", err
	}
	if len(machines) == 0 {
		return "", errors.New("no engine machine")
	}
	m := machines[0]
	if m.Name == "" || m.ConfigDir.Path == "" {
		return "", errors.New("machine config location unknown")
	}
	return filepath.Join(m.ConfigDir.Path, m.Name+".json"), nil
}

// shareSourcesFromConfig extracts the Mounts[].Source list from a podman
// machine config JSON.
func shareSourcesFromConfig(cfgData []byte) ([]string, error) {
	var cfg struct {
		Mounts []struct {
			Source string `json:"Source"`
		} `json:"Mounts"`
	}
	if err := json.Unmarshal(cfgData, &cfg); err != nil {
		return nil, err
	}
	var roots []string
	for _, mnt := range cfg.Mounts {
		if mnt.Source != "" {
			roots = append(roots, mnt.Source)
		}
	}
	if len(roots) == 0 {
		return nil, errors.New("machine has no shares configured")
	}
	return roots, nil
}

// resolveSharedRoots is the uncached core of platformSharedRoots: the
// machine's real share sources when discoverable, else the stock defaults.
// Falling back (rather than failing) keeps the guard conservative: the
// defaults reject anything a stock machine cannot mount anyway.
func resolveSharedRoots() []string {
	if roots, err := machineShareRoots(); err == nil && len(roots) > 0 {
		return roots
	}
	return defaultSharedRoots
}

var (
	machineRootsOnce sync.Once
	machineRoots     []string
)

// platformSharedRoots returns the host path prefixes the active container
// engine can bind on macOS: the podman machine's configured virtiofs
// shares (honoring extra shares), or the stock defaults when detection is
// impossible (no podman binary, no machine yet, unreadable config).
func platformSharedRoots() []string {
	machineRootsOnce.Do(func() { machineRoots = resolveSharedRoots() })
	return machineRoots
}

// fatFamily lists the macOS filesystems the machine hypervisors (libkrun/
// krunkit) cannot serve over virtiofs: lookups on such shares return ENOENT
// even though the device and guest mount exist, because FAT-family
// filesystems carry no POSIX inode/permission semantics (verified against
// krunkit on 2026-11-20: exFAT volume, exFAT image subdir and FAT32
// partition all fail; APFS dir and APFS image both serve).
var fatFamily = map[string]bool{
	"exfat":   true,
	"msdos":   true,
	"msdosfs": true,
	"fat":     true,
}

// fsTypeOf reports the filesystem name holding path. Test seam; production
// impl stats the path.
var fsTypeOf = func(path string) (string, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return "", err
	}
	name := make([]byte, 0, len(st.Fstypename))
	for _, c := range st.Fstypename {
		if c == 0 {
			break
		}
		name = append(name, byte(c))
	}
	return string(name), nil
}

// platformShareableFS rejects paths on filesystems the VM runtime cannot
// serve through a share, so ws fails with the actual cause instead of the
// engine's cryptic "statfs: no such file or directory" mid-run.
func platformShareableFS(abs string) error {
	fstype, err := fsTypeOf(abs)
	if err != nil {
		return nil // unresolvable → let the engine's own error surface
	}
	if fatFamily[fstype] {
		return fmt.Errorf(
			"%s is on a FAT-family volume (%s) — the macOS VM runtime's virtiofs cannot share FAT-family filesystems (bind mounts would be unreadable in the container). Move the workspace to an APFS location (e.g. under /Users) or reformat the volume",
			abs, fstype,
		)
	}
	return nil
}
