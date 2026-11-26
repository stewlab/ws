// Package runtimemod loads declarative container runtime module definitions
// (runtime.toml). Runtime modules describe every external container engine ws
// can drive — binary candidates, version probes, connection handling,
// capability flags, and the argv fragments for each operation — so the
// run/execute/volume paths negotiate capabilities instead of branching on
// hard-coded engine names. The embedded spod engine is the only native
// runtime and is not described by a module.
//
// Definitions are discovered in ascending precedence:
//  1. builtin: templates/runtimes/<id>/runtime.toml (embedded FS)
//  2. user:    ~/.config/ws/runtimes/<id>/runtime.toml
//  3. workspace: .ws/runtimes/<id>/runtime.toml
//
// A later layer with the same id overrides an earlier one, mirroring the
// service-module discovery in internal/module.
package runtimemod

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"github.com/pelletier/go-toml/v2"
)

// Definition is a parsed runtime.toml. Every field has a documented default
// (see Parse); an absent capability is false.
type Definition struct {
	ID           string   `toml:"id" json:"id"`
	Name         string   `toml:"name" json:"name"`
	Description  string   `toml:"description" json:"description"`
	Platforms    []string `toml:"platforms,omitempty" json:"platforms,omitempty"`
	AutoPriority int      `toml:"auto_priority,omitempty" json:"auto_priority,omitempty"`
	Binaries     []string `toml:"binaries,omitempty" json:"binaries,omitempty"`

	Version      VersionProbe   `toml:"version,omitempty" json:"version,omitempty"`
	Connection   ConnectionSpec `toml:"connection,omitempty" json:"connection,omitempty"`
	Capabilities CapabilitySet  `toml:"-" json:"capabilities"`

	Args map[string][]string `toml:"args,omitempty" json:"args,omitempty"`
	Ops  map[string][]string `toml:"ops,omitempty" json:"ops,omitempty"`
	Env  map[string]string   `toml:"env,omitempty" json:"env,omitempty"`

	// Gui holds engine-environment GUI facts (see GuiSpec).
	Gui GuiSpec `toml:"gui,omitempty" json:"gui,omitempty"`

	// Source records the discovery layer: "builtin", "user", or "workspace".
	Source string `toml:"-" json:"source"`
	// DirName is the directory the definition was loaded from; Parse checks
	// that ID matches it so a renamed directory cannot masquerade as another
	// runtime.
	DirName string `toml:"-" json:"-"`
	// Warnings collects non-fatal schema observations (unknown extensibility
	// keys) for callers to surface; they never block loading.
	Warnings []string `toml:"-" json:"warnings,omitempty"`
}

// VersionProbe describes how to query and parse the engine version.
type VersionProbe struct {
	Args    []string `toml:"args,omitempty" json:"args,omitempty"`
	Regex   string   `toml:"regex,omitempty" json:"regex,omitempty"`
	Minimum string   `toml:"minimum,omitempty" json:"minimum,omitempty"`
}

// ConnectionSpec describes how the engine client reaches the engine.
// Mode is "local" (direct CLI), "socket", or "remote". Env lists environment
// variables (e.g. CONTAINER_HOST, DOCKER_HOST) that, when set, are trusted
// verbatim and skip socket probing. Preflight is an optional argv run before
// use whose failure yields the module's hint text (e.g. `podman machine
// inspect` when the machine is stopped).
type ConnectionSpec struct {
	Mode      string   `toml:"mode,omitempty" json:"mode,omitempty"`
	Env       []string `toml:"env,omitempty" json:"env,omitempty"`
	Preflight []string `toml:"preflight,omitempty" json:"preflight,omitempty"`
	// Reachability declares how ws ensures the engine is up before a run:
	// "machine" = managed VM started via `<bin> machine start` when inspect
	// reports a non-running state; "daemon" = probe with `<bin> info`, name
	// the fix on failure; empty = the engine's own errors speak for it.
	Reachability string `toml:"reachability,omitempty" json:"reachability,omitempty"`
}

// GuiSpec describes GUI facts of the engine environment. X11DisplayHost is
// the hostname, resolvable from inside this engine's containers, that
// reaches the HOST's X server: host.containers.internal for podman machine,
// host.docker.internal for Docker Desktop, the vmnet gateway (192.168.64.1)
// for Apple container. Empty means the generic host.containers.internal
// default applies.
type GuiSpec struct {
	X11DisplayHost string `toml:"x11_display_host,omitempty" json:"x11_display_host,omitempty"`
}

// CapabilitySet holds the boolean capability flags plus the optional
// keep-id fallback argv fragment (used when keep_id is false but a user
// mapping is still wanted, e.g. --user {uid}:{gid} on macOS). The set is
// parsed manually in Parse because [capabilities] mixes a string field
// with boolean flags, which struct tags alone cannot express.
type CapabilitySet struct {
	Flags          map[string]bool            `json:"flags,omitempty"`
	Platform       map[string]map[string]bool `json:"platform,omitempty"`
	KeepIDFallback string                     `json:"keep_id_fallback,omitempty"`
}

// Enabled reports whether the named capability flag is true.
func (c CapabilitySet) Enabled(name string) bool { return c.Flags[name] }

// definitionFile is the file name inside each runtime module directory.
const definitionFile = "runtime.toml"

// knownPlatforms is the accepted GOOS vocabulary for the platforms field.
var knownPlatforms = map[string]bool{
	"linux": true, "darwin": true, "windows": true,
	"freebsd": true, "openbsd": true, "netbsd": true,
}

// knownTopLevel keys of runtime.toml; anything else produces a warning
// (forward compatibility) rather than an error.
var knownTopLevel = map[string]bool{
	"id": true, "name": true, "description": true, "platforms": true,
	"auto_priority": true, "binaries": true, "version": true,
	"connection": true, "capabilities": true, "args": true, "ops": true,
	"env": true, "gui": true,
}

// knownArgKeys are the [args] fragment names ws understands today. Unknown
// keys warn (modules may carry fragments for newer ws versions).
var knownArgKeys = map[string]bool{
	"name": true, "hostname": true, "label": true, "userns_keep_id": true,
	"user": true, "security_label_disable": true, "security_unmask_all": true,
	"security_no_new_privileges": true, "seccomp": true, "pids_limit": true,
	"shm_size": true, "init": true, "network_host": true, "network": true,
	"publish": true, "extra_host": true, "volume": true, "device": true,
	"env": true, "entrypoint": true, "detach": true, "interactive": true,
	"arch": true, "platform": true, "tmpfs": true, "read_only": true,
	"memory": true, "cpus": true, "gpus": true, "cgroup_parent": true,
	"pid": true, "ipc": true, "userns": true, "workdir": true,
	"restart": true, "rm": true, "pull": true,
}

// Parse reads a runtime.toml payload. dirName is the directory the payload
// was loaded from; ID must equal it. Parse applies defaults and validates;
// it returns the definition with Warnings populated for non-fatal issues.
func Parse(data []byte, dirName string) (Definition, error) {
	var d Definition
	if err := toml.Unmarshal(data, &d); err != nil {
		return d, fmt.Errorf("runtime definition %q: %w", dirName, err)
	}
	d.DirName = dirName

	// Second pass over the raw document: [capabilities] mixes a string
	// (keep_id_fallback) with boolean flags, which struct tags alone cannot
	// express, and unknown top-level keys must warn rather than disappear.
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return d, fmt.Errorf("runtime definition %q: %w", dirName, err)
	}
	for k, v := range raw {
		if k == "capabilities" {
			caps, ok := v.(map[string]any)
			if !ok {
				return d, fmt.Errorf("runtime module %q: [capabilities] must be a table", dirName)
			}
			if err := extendParseCapabilities(dirName, caps, &d.Capabilities); err != nil {
				return d, err
			}
			continue
		}
		if !knownTopLevel[k] {
			d.Warnings = append(d.Warnings,
				fmt.Sprintf("runtime module %q: unknown top-level key %q (written by a newer ws?)", dirName, k))
		}
	}
	for k := range d.Args {
		if !knownArgKeys[k] {
			d.Warnings = append(d.Warnings,
				fmt.Sprintf("runtime module %q: unknown [args] fragment %q (extensible, but ws will not use it)", dirName, k))
		}
	}

	applyDefaults(&d)
	if err := d.Validate(); err != nil {
		return d, err
	}
	return d, nil
}

// applyDefaults fills every omitted field with its documented default.
func applyDefaults(d *Definition) {
	if d.AutoPriority == 0 {
		d.AutoPriority = 100
	}
	if d.Name == "" {
		d.Name = d.ID
	}
	if len(d.Binaries) == 0 && d.ID != "" {
		d.Binaries = []string{d.ID}
	}
	if len(d.Platforms) == 0 {
		for p := range knownPlatforms {
			d.Platforms = append(d.Platforms, p)
		}
		sort.Strings(d.Platforms)
	}
	if d.Connection.Mode == "" {
		d.Connection.Mode = "local"
	}
	if d.Capabilities.Flags == nil {
		d.Capabilities.Flags = map[string]bool{}
	}
}

// SupportsPlatform reports whether the module runs on the given GOOS.
func (d Definition) SupportsPlatform(goos string) bool {
	for _, p := range d.Platforms {
		if p == goos {
			return true
		}
	}
	return false
}

// ResolveBinary returns the first binaries[] candidate found on PATH, or "".
func (d Definition) ResolveBinary() string {
	for _, bin := range d.Binaries {
		if path, err := exec.LookPath(bin); err == nil && path != "" {
			return path
		}
	}
	return ""
}

// SortedIDs returns the map's ids in deterministic order.
func SortedIDs(defs map[string]Definition) []string {
	ids := make([]string, 0, len(defs))
	for id := range defs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// userDir returns the user-global runtime module directory, or "" when the
// home directory cannot be determined.
func userDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "ws", "runtimes")
}
