package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"ws/internal/osinfo"
	"ws/internal/qemu"
	"ws/internal/runtimemod"
)

// MountSpec defines a bind mount source, target, and mount options.
type MountSpec struct {
	Source  string `toml:"source"`
	Target  string `toml:"target"`
	Options string `toml:"options,omitempty"`
}

// HardwareConfig defines hardware passthrough toggles.
type HardwareConfig struct {
	GPU   bool `toml:"gpu"`
	Audio bool `toml:"audio"`
	KVM   bool `toml:"kvm"`
}

// SecurityConfig defines declarative exposure and container sandbox defaults in [security].
type SecurityConfig struct {
	DefaultExposure string `toml:"default_exposure,omitempty"` // "localhost" (default) or "lan"
	Sandbox         string `toml:"sandbox,omitempty"`          // "standard" (default), "strict", "permissive", "microvm"
}

// ModuleConfig defines a module activation and parameter overrides in [modules.<name>].
type ModuleConfig struct {
	Enabled   *bool             `toml:"enabled,omitempty"`
	Port      string            `toml:"port,omitempty"`
	Exposure  string            `toml:"exposure,omitempty"` // "localhost" or "lan"
	BindIP    string            `toml:"bind_ip,omitempty"`
	Command   any               `toml:"command,omitempty"`
	Env       map[string]string `toml:"env,omitempty"`
	DataPaths []string          `toml:"data_paths,omitempty"`
	Params    map[string]string `toml:"params,omitempty"`
}

// RemoteConfig defines a consume-only remote ws appliance in
// [remotes.<name>]. Services maps a service module id to its port ("" uses
// the module's declared default). The five per-module port keys are a
// legacy spelling: they fold into Services on load and are never written.
type RemoteConfig struct {
	URL      string            `toml:"url"`
	Services map[string]string `toml:"services,omitempty"`

	ForgejoPort  string `toml:"forgejo_port,omitempty"`
	OllamaPort   string `toml:"ollama_port,omitempty"`
	RegistryPort string `toml:"registry_port,omitempty"`
	SccachePort  string `toml:"sccache_port,omitempty"`
	SitesPort    string `toml:"sites_port,omitempty"`
}

// ModuleRemote describes a service module's [remote] declaration for
// remote env injection.
type ModuleRemote struct {
	Port string
	Env  map[string]string
}

// RemoteEnvLookup resolves module id -> [remote] declaration for the given
// workspace root. The module package installs the implementation at init.
var RemoteEnvLookup func(wsRoot string) map[string]ModuleRemote

// InterpolateEnv substitutes {{name}} placeholders with params.
func InterpolateEnv(tpl string, params map[string]string) string {
	return envTokenRe.ReplaceAllStringFunc(tpl, func(m string) string {
		if v, ok := params[m[2:len(m)-2]]; ok {
			return v
		}
		return m
	})
}

var envTokenRe = regexp.MustCompile(`\{\{[a-z_]+\}\}`)

// legacyRemotePorts maps the legacy per-module port keys to service ids.
var legacyRemotePorts = []struct {
	key     string
	service string
	field   func(*RemoteConfig) string
}{
	{"forgejo_port", "forgejo", func(r *RemoteConfig) string { return r.ForgejoPort }},
	{"ollama_port", "ollama", func(r *RemoteConfig) string { return r.OllamaPort }},
	{"registry_port", "registry", func(r *RemoteConfig) string { return r.RegistryPort }},
	{"sccache_port", "sccache", func(r *RemoteConfig) string { return r.SccachePort }},
	{"sites_port", "sites", func(r *RemoteConfig) string { return r.SitesPort }},
}

// foldLegacyRemotePorts moves the legacy per-module port keys into Services
// and returns one deprecation note per folded key (the legacy keys are
// never written back).
func (r *RemoteConfig) foldLegacyRemotePorts() []string {
	var notes []string
	if r.Services == nil {
		r.Services = map[string]string{}
	}
	for _, lp := range legacyRemotePorts {
		v := lp.field(r)
		if v == "" {
			continue
		}
		if _, exists := r.Services[lp.service]; !exists {
			notes = append(notes, fmt.Sprintf("[ws] config key '%s' is deprecated — use [remotes.<name>.services] %s = %q (ws config migrate rewrites this file)", lp.key, lp.service, v))
			r.Services[lp.service] = v
		}
		r.clearLegacy(lp.key)
	}
	return notes
}

func (r *RemoteConfig) clearLegacy(key string) {
	for i := range legacyRemotePorts {
		if legacyRemotePorts[i].key == key {
			switch legacyRemotePorts[i].service {
			case "forgejo":
				r.ForgejoPort = ""
			case "ollama":
				r.OllamaPort = ""
			case "registry":
				r.RegistryPort = ""
			case "sccache":
				r.SccachePort = ""
			case "sites":
				r.SitesPort = ""
			}
		}
	}
}

// ProfileConfig represents container execution parameters for a given profile or default set.
type ProfileConfig struct {
	OS                  string                   `toml:"os,omitempty"`
	Distro              string                   `toml:"distro,omitempty"`
	Arch                string                   `toml:"arch,omitempty"`
	Runtime             string                   `toml:"runtime,omitempty"`
	RuntimeBin          string                   `toml:"runtime_bin,omitempty"`
	GuiMode             string                   `toml:"gui_mode,omitempty"`
	HomeMode            string                   `toml:"home_mode,omitempty"`
	HomeVolume          string                   `toml:"home_volume,omitempty"`
	NetworkMode         string                   `toml:"network_mode,omitempty"`
	ShareRuntime        string                   `toml:"share_runtime,omitempty"`
	NestedContainerMode string                   `toml:"nested_container_mode,omitempty"`
	PodmanMode          string                   `toml:"podman_mode,omitempty"`
	Recreate            string                   `toml:"recreate,omitempty"`
	ShmSize             string                   `toml:"shm_size,omitempty"`
	PidsLimit           int                      `toml:"pids_limit,omitempty"`
	ContainerName       string                   `toml:"container_name,omitempty"`
	ImageName           string                   `toml:"image_name,omitempty"`
	Terminal            string                   `toml:"terminal,omitempty"`
	Shell               string                   `toml:"shell,omitempty"`
	QemuMode            string                   `toml:"qemu_mode,omitempty"`
	Containerfile       string                   `toml:"containerfile,omitempty"`
	PackagesFile        string                   `toml:"packages_file,omitempty"`
	Entrypoint          string                   `toml:"entrypoint,omitempty"`
	BuildContext        string                   `toml:"build_context,omitempty"`
	UpdateOnCreate      *bool                    `toml:"update_on_create,omitempty"`
	UpdateCommand       any                      `toml:"update_command,omitempty"`
	Ports               []string                 `toml:"ports,omitempty"`
	Mounts              []MountSpec              `toml:"mounts,omitempty"`
	Envs                map[string]string        `toml:"envs,omitempty"`
	Services            map[string]ServiceConfig `toml:"services,omitempty"`
	Sandbox             string                   `toml:"sandbox,omitempty"`  // "standard", "strict", "permissive", "microvm"
	Exposure            string                   `toml:"exposure,omitempty"` // "localhost" or "lan"
	Uses                []string                 `toml:"uses,omitempty"`     // list of module names
}

// BackupConfig defines declarative Borg + Rclone backup settings in config.toml.
type BackupConfig struct {
	Repo         string   `toml:"repo,omitempty"`
	Host         string   `toml:"host,omitempty"`
	User         string   `toml:"user,omitempty"`
	RemotePath   string   `toml:"remote_path,omitempty"`
	Sources      []string `toml:"sources,omitempty"`
	Excludes     []string `toml:"excludes,omitempty"`
	KeepDaily    int      `toml:"keep_daily,omitempty"`
	KeepWeekly   int      `toml:"keep_weekly,omitempty"`
	KeepMonthly  int      `toml:"keep_monthly,omitempty"`
	KeepYearly   int      `toml:"keep_yearly,omitempty"`
	RcloneSync   *bool    `toml:"rclone_sync,omitempty"`
	RcloneDest   string   `toml:"rclone_dest,omitempty"`
	RcloneConfig string   `toml:"rclone_config,omitempty"`
	RcloneSource string   `toml:"rclone_source,omitempty"` // Mirror sync source (default: the repo itself)
	Target       string   `toml:"target,omitempty"`        // Where backup processes run: "host" (default), "container", or "sidecar"
	Image        string   `toml:"image,omitempty"`         // Sidecar image for target = "sidecar"; empty means DefaultBorgSidecarImage
}

// TaskConfig defines a declarative task in [tasks.<name>].
type TaskConfig struct {
	Description string            `toml:"description,omitempty"`
	Command     any               `toml:"command"` // string or []string
	Env         map[string]string `toml:"env,omitempty"`
	WorkDir     string            `toml:"workdir,omitempty"`
	Target      string            `toml:"target,omitempty"` // "host" (default) or "container"
}

// ServiceConfig defines a declarative background container service in [services.<name>].
type ServiceConfig struct {
	Description string            `toml:"description,omitempty"`
	Command     any               `toml:"command"` // string or []string
	Env         map[string]string `toml:"env,omitempty"`
	WorkDir     string            `toml:"workdir,omitempty"`
	User        string            `toml:"user,omitempty"`
	Port        string            `toml:"port,omitempty"`
	Protocol    string            `toml:"protocol,omitempty"`   // "http" (default), "ssh", "tcp"
	Exposure    string            `toml:"exposure,omitempty"`   // "localhost" (default) or "lan"
	BindIP      string            `toml:"bind_ip,omitempty"`    // explicit bind IP override
	AccessURL   string            `toml:"access_url,omitempty"` // optional explicit access URL template
	HealthURL   string            `toml:"health_url,omitempty"`
	DataPaths   []string          `toml:"data_paths,omitempty"`
	DependsOn   []string          `toml:"depends_on,omitempty"`
	AutoStart   *bool             `toml:"auto_start,omitempty"`
}

// BootstrapOption represents a single option in a select or multiselect prompt.
type BootstrapOption struct {
	Label string `toml:"label"`
	Value string `toml:"value"`
}

// BootstrapPrompt represents a single interactive onboarding prompt in [[bootstrap.prompts]].
type BootstrapPrompt struct {
	ID          string            `toml:"id"`
	Type        string            `toml:"type"` // "select", "multiselect", "input", "confirm"
	Title       string            `toml:"title"`
	Description string            `toml:"description,omitempty"`
	Default     any               `toml:"default,omitempty"`
	Defaults    []string          `toml:"defaults,omitempty"`
	Options     []BootstrapOption `toml:"options,omitempty"`
	When        string            `toml:"when,omitempty"` // e.g. "services:borg-sshd"
}

// BootstrapConfig defines declarative onboarding in [bootstrap].
type BootstrapConfig struct {
	Title       string            `toml:"title,omitempty"`
	Description string            `toml:"description,omitempty"`
	Prompts     []BootstrapPrompt `toml:"prompts,omitempty"`
}

// CommandSlice converts a TOML string or string array command into a []string.
// A single string is executed via sh -c <cmd> if it contains spaces or shell metacharacters.
func CommandSlice(raw any) []string {
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil
		}
		if strings.ContainsAny(s, " \t|&;<>()$`\\\"'\n") {
			return []string{"sh", "-c", s}
		}
		return []string{s}
	case []string:
		return v
	case []any:
		var out []string
		for _, item := range v {
			out = append(out, fmt.Sprintf("%v", item))
		}
		return out
	default:
		return nil
	}
}

// Config is the top-level configuration structure.
type Config struct {
	Version        string                   `toml:"version"`
	DefaultProfile string                   `toml:"default_profile"`
	Defaults       ProfileConfig            `toml:"defaults"`
	Hardware       HardwareConfig           `toml:"hardware"`
	Mounts         []MountSpec              `toml:"mounts"`
	Envs           map[string]string        `toml:"envs"`
	Profiles       map[string]ProfileConfig `toml:"profiles"`
	Backup         *BackupConfig            `toml:"backup,omitempty"`
	Tasks          map[string]TaskConfig    `toml:"tasks,omitempty"`
	Services       map[string]ServiceConfig `toml:"services,omitempty"`
	Bootstrap      *BootstrapConfig         `toml:"bootstrap,omitempty"`
	Security       SecurityConfig           `toml:"security,omitempty"`
	Modules        map[string]ModuleConfig  `toml:"modules,omitempty"`
	Remotes        map[string]RemoteConfig  `toml:"remotes,omitempty"`

	// VolumeHelperImage is the image used by volume backup/restore helper
	// containers. Default: DefaultVolumeHelperImage.
	VolumeHelperImage string `toml:"volume_helper_image,omitempty"`
	// Deprecations collects the deprecated keys/values seen during load so
	// WarnDeprecationsOnce can surface them exactly once per workspace.
	Deprecations []string `toml:"-"`
	// LoadedPath records which config file was loaded, if any.
	LoadedPath string `toml:"-"`
	// wsRoot records the workspace the config was loaded for so Resolve
	// can discover workspace-local module definitions.
	wsRoot string `toml:"-"`
}

// DefaultConfig returns a fully populated default configuration.
func DefaultConfig() *Config {
	return &Config{
		Version:           "1",
		DefaultProfile:    "default",
		VolumeHelperImage: DefaultVolumeHelperImage,
		Defaults: ProfileConfig{
			OS:                  "ubuntu",
			Arch:                "native",
			Runtime:             "auto",
			GuiMode:             "none",
			HomeMode:            "isolated",
			HomeVolume:          DefaultHomeVolumeDir,
			NetworkMode:         "host",
			ShareRuntime:        "minimal",
			NestedContainerMode: "off",
			ShmSize:             "2g",
			PidsLimit:           8192,
			Terminal:            "kitty",
			Shell:               "/bin/bash",
			QemuMode:            "container-static",
		},
		Security: SecurityConfig{
			DefaultExposure: "localhost",
			Sandbox:         "standard",
		},
		Hardware: HardwareConfig{
			GPU:   true,
			Audio: true,
			KVM:   true,
		},
		Mounts: []MountSpec{
			{Source: "~/.agents/skills", Target: "~/.agents/skills"},
			{Source: "~/.local/share/stewlab", Target: "~/.local/share/stewlab"},
		},
		Envs: map[string]string{
			"COLORTERM": "truecolor",
		},
		Profiles: map[string]ProfileConfig{
			"arch": {
				OS:            "arch",
				ContainerName: "ws-arch",
			},
			"ubuntu": {
				OS:            "ubuntu",
				ContainerName: "ws-ubuntu",
				GuiMode:       "labwc",
				Shell:         "/bin/bash",
			},
			"fedora": {
				OS:            "fedora",
				ContainerName: "ws-fedora",
				Shell:         "/bin/bash",
			},
			"alpine": {
				OS:            "alpine",
				ContainerName: "ws-alpine",
				GuiMode:       "direct",
				Shell:         "/bin/sh",
			},
			"freebsd": {
				OS:            "freebsd",
				ContainerName: "ws-freebsd",
				GuiMode:       "none",
				Shell:         "/bin/sh",
			},
			"cross-arm64": {
				OS:            "ubuntu",
				Arch:          "aarch64",
				ContainerName: "ws-arm64",
				QemuMode:      "container-static",
			},
			// "desktop" is also shipped as an init template
			// (ws init --template desktop); keep it in step with
			// templates/config.toml, which TestReferenceProfilesMatch asserts.
			"desktop": {
				OS:            "ubuntu",
				Arch:          "native",
				GuiMode:       "labwc",
				Shell:         "/bin/bash",
				ContainerName: "ws-desktop",
			},
		},
	}
}

// Home volume location settings. home_volume selects where home_mode =
// "isolated" stores the user's persistent home: "engine" keeps the legacy
// engine-managed named volume (wherever the engine puts volumes), while any
// other value is a directory path — resolved against the workspace root when
// relative — under which the home lives as <container>-home/. The default
// keeps home data inside the workspace, visible and deletable with ws rm.
const (
	// DefaultHomeVolumeDir is the default home_volume, relative to the
	// workspace root.
	DefaultHomeVolumeDir = ".ws/volumes"
	// HomeVolumeEngine selects an engine-managed named volume at whatever
	// location the engine assigns (the pre-location-setting behavior).
	HomeVolumeEngine = "engine"
)

// HomeVolumeName returns the home volume name for a container. In engine
// mode it is the named volume; in directory mode it is the directory name
// under the configured home_volume path.
func HomeVolumeName(containerName string) string {
	return containerName + "-home"
}

// DefaultContainerName derives the per-directory default container name:
// ws-<directory>, with characters the engine rejects mapped to dashes.
func DefaultContainerName(dir string) string {
	base := filepath.Base(dir)
	var b strings.Builder
	b.WriteString("ws-")
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// DefaultImageName derives the per-workspace image tag: ws-<directory>,
// suffixed with the git branch when the workspace is a repository, so
// different branches build distinguishable images. Detached or non-git
// workspaces get no suffix. The result is lowercase because OCI repository
// names reject uppercase even though container names accept it.
func DefaultImageName(workspaceRoot string) string {
	name := strings.ToLower(DefaultContainerName(workspaceRoot))
	if branch := gitBranch(workspaceRoot); branch != "" {
		suffix := "-" + strings.ToLower(sanitizeName(branch))
		if len(name)+len(suffix) > 110 {
			suffix = suffix[:110-len(name)]
		}
		name += suffix
	}
	return name + ":latest"
}

// gitBranch reports the current branch of a repository, or "" when the
// directory is not a repository or the checkout is detached.
func gitBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	branch := strings.TrimSpace(string(out))
	if branch == "" || branch == "HEAD" {
		return ""
	}
	return branch
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// ConfigPaths returns the search paths for configuration files in order of priority.
// Declarative workspace configuration lives in .ws/config.toml only; a bare
// config.toml at the workspace root is deliberately not consulted so other
// tools sharing that convention cannot hijack ws.
func ConfigPaths(workspaceRoot string) []string {
	var paths []string
	if workspaceRoot != "" {
		paths = append(paths, filepath.Join(workspaceRoot, ".ws", "config.toml"))
	}
	home, err := os.UserHomeDir()
	if err == nil {
		paths = append(paths, filepath.Join(home, ".config", "ws", "config.toml"))
	}
	return paths
}

// FindConfigFile returns the config file Load would read for this
// workspace, or "" when none exists and built-in defaults apply.
func FindConfigFile(workspaceRoot string) string {
	for _, p := range ConfigPaths(workspaceRoot) {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Load attempts to load a config from the given path or from standard search locations.
func Load(explicitPath, workspaceRoot string) (*Config, error) {
	cfg := DefaultConfig()

	var targetPath string
	if explicitPath != "" {
		resolved := ResolveFilePath(explicitPath, workspaceRoot)
		if _, err := os.Stat(resolved); err != nil {
			return nil, fmt.Errorf("config file not found: %s", explicitPath)
		}
		targetPath = resolved
	} else {
		for _, p := range ConfigPaths(workspaceRoot) {
			if _, err := os.Stat(p); err == nil {
				targetPath = p
				break
			}
		}
	}

	if targetPath == "" {
		// No config on disk; return defaults
		return cfg, nil
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		return nil, fmt.Errorf("reading config file %s: %w", targetPath, err)
	}

	// Seeded defaults would mask legacy-only podman_mode and distro during
	// folding: a file with only `distro = 'ubuntu'` must reach foldDeprecated
	// with an empty OS so the legacy value is promoted, not overwritten by
	// the seeded 'arch'.
	defaultNestedMode := cfg.Defaults.NestedContainerMode
	cfg.Defaults.NestedContainerMode = ""
	defaultOS := cfg.Defaults.OS
	cfg.Defaults.OS = ""
	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parsing config file %s: %w", targetPath, err)
	}

	// Merge gitignored local TOML overrides (.ws/local.toml and .ws/config.local.toml) if present.
	if workspaceRoot != "" {
		for _, localName := range []string{"local.toml", "config.local.toml"} {
			localPath := filepath.Join(workspaceRoot, ".ws", localName)
			if localData, lErr := os.ReadFile(localPath); lErr == nil {
				if err := toml.Unmarshal(localData, cfg); err != nil {
					return nil, fmt.Errorf("parsing local config override %s: %w", localPath, err)
				}
			}
		}
	}

	cfg.foldDeprecated()
	if cfg.Defaults.NestedContainerMode == "" {
		cfg.Defaults.NestedContainerMode = defaultNestedMode
	}
	if cfg.Defaults.OS == "" {
		cfg.Defaults.OS = defaultOS
	}
	cfg.normalizeArch()

	cfg.LoadedPath = targetPath
	cfg.wsRoot = workspaceRoot
	return cfg, cfg.Validate()
}

// Save writes the configuration to the specified path.
func (c *Config) Save(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("creating directory %s: %w", dir, err)
	}

	data, err := toml.Marshal(c.sanitizedForSave())
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}

	header := []byte("# ws Container Configuration\n# Generated automatically; user edits preserved.\n\n")
	full := append(header, data...)

	// Write through a temporary file in the destination directory and rename
	// into place: an interrupted save must never truncate an existing config.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, full, 0644); err != nil {
		return fmt.Errorf("writing config file %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("replacing config file %s: %w", path, err)
	}
	EnsureGitignore(dir)
	c.LoadedPath = path
	return nil
}

// EnsureGitignore ensures that .ws/.gitignore exists, keeping config.toml and templates
// committed to Git while ensuring transient logs and cache files remain ignored.
// gitignoreStandardEntries are the transient artifacts ws maintains inside
// .ws/. Every workspace's .gitignore must cover them — including token, the
// workspace auth secret, which must never be committed.
var gitignoreStandardEntries = []string{
	"logs/",
	"*.log",
	"cache/",
	"tmp/",
	"run-state.json",
	"state.json",
	"local.lua",
	"local.toml",
	"config.local.toml",
	"token",
	"backups/",
	"volumes/",
}

const gitignoreHeader = `# ws transient runtime artifacts
# Keep this file committed so .ws/config.toml, .ws/ws.lua, and templates are tracked in git.
`

// EnsureGitignore creates .ws/.gitignore for a fresh workspace, or appends
// any standard entry an existing file is missing. User-added lines are
// never touched or reordered.
func EnsureGitignore(wsDir string) {
	if filepath.Base(wsDir) != ".ws" {
		return
	}
	giPath := filepath.Join(wsDir, ".gitignore")
	existing, err := os.ReadFile(giPath)
	if err != nil {
		content := gitignoreHeader + strings.Join(gitignoreStandardEntries, "\n") + "\n"
		_ = os.WriteFile(giPath, []byte(content), 0644)
		return
	}
	have := make(map[string]bool, len(existing))
	for _, line := range strings.Split(string(existing), "\n") {
		have[strings.TrimSpace(line)] = true
	}
	var missing []string
	for _, entry := range gitignoreStandardEntries {
		if !have[entry] {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return
	}
	out := string(existing)
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	out += strings.Join(missing, "\n") + "\n"
	_ = os.WriteFile(giPath, []byte(out), 0644)
}

// Validate ensures all configuration fields have allowable values.
func (c *Config) Validate() error {
	if c.Version != "1" && c.Version != "" {
		return fmt.Errorf("unsupported config version: %s (expected '1')", c.Version)
	}

	validOSes := map[string]bool{}
	for _, supported := range osinfo.List() {
		validOSes[supported.ID] = true
	}
	validRuntimes := map[string]bool{"": true, "auto": true, "spod": true, "custom": true}
	for _, id := range runtimemod.KnownIDs() {
		validRuntimes[id] = true
	}
	validGuiModes := map[string]bool{"sway": true, "labwc": true, "cage": true, "direct": true, "x11": true, "none": true}
	validHomeModes := map[string]bool{"isolated": true, "host": true, "none": true}
	validNetModes := map[string]bool{"private": true, "host": true}
	validNestedModes := map[string]bool{"nested": true, "shared": true, "off": true}
	validRecreate := map[string]bool{"": true, "ask": true, "auto": true, "off": true}

	check := func(where, osName, r, g, h, n, nested string) error {
		targetOS := osName
		if targetOS != "" && !validOSes[targetOS] {
			return fmt.Errorf("%s: invalid OS '%s'", where, targetOS)
		}
		if r != "" && !validRuntimes[r] && !strings.ContainsAny(r, `/\:`) {
			return fmt.Errorf("%s: invalid runtime '%s' (runtime modules: %s; a binary path also works)", where, r, strings.Join(runtimemod.KnownIDs(), ", "))
		}
		if g != "" && !validGuiModes[g] {
			return fmt.Errorf("%s: invalid gui_mode '%s'", where, g)
		}
		if h != "" && !validHomeModes[h] {
			return fmt.Errorf("%s: invalid home_mode '%s'", where, h)
		}
		if n != "" && !validNetModes[n] {
			return fmt.Errorf("%s: invalid network_mode '%s'", where, n)
		}
		if nested != "" && !validNestedModes[nested] {
			return fmt.Errorf("%s: invalid nested_container_mode '%s'", where, nested)
		}
		// Cross-check the mode against what the OS image can actually run:
		// a compositor that was never packaged cannot start, and nested
		// containers need the setcap'd mapping helpers.
		if targetOS != "" && (g != "" || nested != "") {
			if d, err := osinfo.Get(targetOS); err == nil {
				if g != "" && g != "x11" && !d.SupportsGuiMode(g) {
					return fmt.Errorf("%s: gui_mode '%s' is not available for %s (installed compositors support: %s)",
						where, g, d.Name, strings.Join(d.SupportedGuiModes, ", "))
				}
				if nested != "" && nested != "off" && !d.SupportsNested {
					return fmt.Errorf("%s: nested_container_mode '%s' is not available for %s (no setcap'd user-namespace helpers in the image)",
						where, nested, d.Name)
				}
			}
		}
		return nil
	}

	validSandboxes := map[string]bool{"": true, "standard": true, "strict": true, "permissive": true, "microvm": true}
	validExposures := map[string]bool{"": true, "localhost": true, "lan": true}

	if !validSandboxes[c.Security.Sandbox] {
		return fmt.Errorf("security: invalid sandbox %q (expected standard, strict, permissive, or microvm)", c.Security.Sandbox)
	}
	if !validExposures[c.Security.DefaultExposure] {
		return fmt.Errorf("security: invalid default_exposure %q (expected localhost or lan)", c.Security.DefaultExposure)
	}
	if !validSandboxes[c.Defaults.Sandbox] {
		return fmt.Errorf("defaults: invalid sandbox '%s' (standard, strict, permissive, or microvm)", c.Defaults.Sandbox)
	}
	if !validExposures[c.Defaults.Exposure] {
		return fmt.Errorf("defaults: invalid exposure '%s' (localhost or lan)", c.Defaults.Exposure)
	}

	if err := check("defaults",
		c.Defaults.OS, c.Defaults.Runtime, c.Defaults.GuiMode, c.Defaults.HomeMode,
		c.Defaults.NetworkMode, c.Defaults.NestedContainerMode); err != nil {
		return err
	}
	if hv := c.Defaults.HomeVolume; hv != "" && hv != HomeVolumeEngine && strings.TrimSpace(hv) != hv {
		return fmt.Errorf("defaults: invalid home_volume %q (expected 'engine' or a directory path)", hv)
	}
	if rc := c.Defaults.Recreate; !validRecreate[rc] {
		return fmt.Errorf("defaults: invalid recreate '%s' (ask, auto, or off)", rc)
	}

	// Profiles are validated eagerly too — a typo in a rarely-used profile
	// should fail at load time, not when the user finally invokes it.
	for name, prof := range c.Profiles {
		if !validSandboxes[prof.Sandbox] {
			return fmt.Errorf("profile '%s': invalid sandbox '%s' (standard, strict, permissive, or microvm)", name, prof.Sandbox)
		}
		if !validExposures[prof.Exposure] {
			return fmt.Errorf("profile '%s': invalid exposure '%s' (localhost or lan)", name, prof.Exposure)
		}
		if err := check(fmt.Sprintf("profile '%s'", name),
			prof.OS, prof.Runtime, prof.GuiMode, prof.HomeMode,
			prof.NetworkMode, prof.NestedContainerMode); err != nil {
			return err
		}
		if hv := prof.HomeVolume; hv != "" && hv != HomeVolumeEngine && strings.TrimSpace(hv) != hv {
			return fmt.Errorf("profile '%s': invalid home_volume %q (expected 'engine' or a directory path)", name, hv)
		}
		if rc := prof.Recreate; !validRecreate[rc] {
			return fmt.Errorf("profile '%s': invalid recreate '%s' (ask, auto, or off)", name, rc)
		}
	}

	return nil
}

// ResolvedProfile represents a flattened, fully populated profile with defaults applied.
type ResolvedProfile struct {
	Name                string
	OS                  string
	Arch                string
	Runtime             string
	RuntimeBin          string
	GuiMode             string
	HomeMode            string
	HomeVolume          string
	NetworkMode         string
	ShareRuntime        string
	NestedContainerMode string
	ShmSize             string
	PidsLimit           int
	ContainerName       string
	ImageName           string
	Terminal            string
	Shell               string
	QemuMode            string
	Containerfile       string
	PackagesFile        string
	Entrypoint          string
	BuildContext        string
	Recreate            string
	UpdateOnCreate      bool
	UpdateCommand       []string
	Ports               []string
	Hardware            HardwareConfig
	Mounts              []MountSpec
	Envs                map[string]string
	Services            map[string]ServiceConfig
	Sandbox             string
	Exposure            string
	Uses                []string
}

// foldDeprecated merges legacy aliases into their canonical keys. Canonical
// values win on conflict; Distro remains populated for internal consumers.
func (c *Config) foldDeprecated() {
	for name, rem := range c.Remotes {
		deps := rem.foldLegacyRemotePorts()
		if len(deps) > 0 {
			c.Deprecations = append(c.Deprecations, deps...)
		}
		c.Remotes[name] = rem
	}
	fold := func(where string, p *ProfileConfig) {
		if p.OS == "" {
			p.OS = p.Distro
		}
		if p.Distro != "" && p.Distro != p.OS {
			c.Deprecations = append(c.Deprecations,
				fmt.Sprintf("[ws] config key '%s.distro' is deprecated — use '%s.os' (ws config migrate rewrites this file)", where, where))
		}
		p.Distro = p.OS
		if p.NestedContainerMode == "" {
			p.NestedContainerMode = p.PodmanMode
		}
		if p.PodmanMode != "" && p.PodmanMode != p.NestedContainerMode {
			c.Deprecations = append(c.Deprecations,
				fmt.Sprintf("[ws] config key '%s.podman_mode' is deprecated — use '%s.nested_container_mode' (ws config migrate rewrites this file)", where, where))
		}
	}
	fold("defaults", &c.Defaults)
	for name, p := range c.Profiles {
		fold("profiles."+name, &p)
		c.Profiles[name] = p
	}
}

// normalizeArch normalizes architecture aliases (amd64 -> x86_64, arm64 -> aarch64)
// while preserving "native" in defaults and leaving omitted profile arches ("")
// unset so profiles inherit defaults.arch.
func (c *Config) normalizeArch() {
	if c.Defaults.Arch == "" {
		c.Defaults.Arch = "native"
	} else {
		c.Defaults.Arch = qemu.NormalizeArchKeepNative(c.Defaults.Arch)
	}
	for name, p := range c.Profiles {
		if p.Arch != "" {
			p.Arch = qemu.NormalizeArchKeepNative(p.Arch)
			c.Profiles[name] = p
		}
	}
}

// sanitizedForSave removes legacy keys and normalizes architectures while
// keeping "native" portable across host architectures and omitted profile
// arches unset so inheritance stays intact.
func (c *Config) sanitizedForSave() *Config {
	out := *c
	out.Defaults.Distro = ""
	out.Defaults.PodmanMode = ""
	out.Profiles = make(map[string]ProfileConfig, len(c.Profiles))
	for name, p := range c.Profiles {
		p.Distro = ""
		p.PodmanMode = ""
		if p.Arch != "" {
			p.Arch = qemu.NormalizeArchKeepNative(p.Arch)
		}
		out.Profiles[name] = p
	}
	if out.Defaults.Arch == "" {
		out.Defaults.Arch = "native"
	} else {
		out.Defaults.Arch = qemu.NormalizeArchKeepNative(out.Defaults.Arch)
	}
	return &out
}

// Resolve merges defaults with a named profile, returning a fully populated ResolvedProfile.
func (c *Config) Resolve(profileName string) (*ResolvedProfile, error) {
	d := c.Defaults
	sandbox := "standard"
	if c.Security.Sandbox != "" {
		sandbox = c.Security.Sandbox
	}
	if d.Sandbox != "" {
		sandbox = d.Sandbox
	}
	exposure := "localhost"
	if c.Security.DefaultExposure != "" {
		exposure = c.Security.DefaultExposure
	}
	if d.Exposure != "" {
		exposure = d.Exposure
	}

	r := &ResolvedProfile{
		Name:                profileName,
		OS:                  d.OS,
		Arch:                d.Arch,
		Runtime:             d.Runtime,
		RuntimeBin:          d.RuntimeBin,
		GuiMode:             d.GuiMode,
		HomeMode:            d.HomeMode,
		HomeVolume:          d.HomeVolume,
		NetworkMode:         d.NetworkMode,
		ShareRuntime:        d.ShareRuntime,
		NestedContainerMode: d.NestedContainerMode,
		ShmSize:             d.ShmSize,
		PidsLimit:           d.PidsLimit,
		ContainerName:       d.ContainerName,
		ImageName:           d.ImageName,
		Terminal:            d.Terminal,
		Shell:               d.Shell,
		QemuMode:            d.QemuMode,
		Containerfile:       d.Containerfile,
		PackagesFile:        d.PackagesFile,
		Entrypoint:          d.Entrypoint,
		BuildContext:        d.BuildContext,
		Recreate:            d.Recreate,
		Hardware:            c.Hardware,
		Mounts:              append([]MountSpec{}, c.Mounts...),
		Envs:                make(map[string]string),
		Services:            make(map[string]ServiceConfig),
		Sandbox:             sandbox,
		Exposure:            exposure,
		Uses:                append([]string{}, d.Uses...),
	}

	for k, v := range c.Services {
		r.Services[k] = v
	}
	for k, v := range d.Services {
		r.Services[k] = v
	}

	if d.UpdateOnCreate != nil {
		r.UpdateOnCreate = *d.UpdateOnCreate
	}
	if d.UpdateCommand != nil {
		r.UpdateCommand = CommandSlice(d.UpdateCommand)
	}
	// [defaults] ports seed the profile; a profile-level ports list
	// replaces them (applyProfile below), matching every other default.
	r.Ports = append([]string{}, d.Ports...)

	for k, v := range c.Envs {
		r.Envs[k] = v
	}
	for k, v := range d.Envs {
		r.Envs[k] = v
	}
	if len(d.Mounts) > 0 {
		r.Mounts = append(r.Mounts, d.Mounts...)
	}

	for _, rem := range c.Remotes {
		baseHost := strings.TrimPrefix(strings.TrimPrefix(rem.URL, "http://"), "https://")
		baseHost = strings.Split(baseHost, "/")[0]
		baseHost = strings.Split(baseHost, ":")[0]
		if baseHost == "" {
			continue
		}
		// Service env is injected from the module definitions' [remote]
		// sections. The lookup is installed by the module package at init
		// (config cannot import module: cycle), so a nil lookup means the
		// module system is absent (unit tests).
		if RemoteEnvLookup != nil {
			remotes := RemoteEnvLookup(c.wsRoot)
			for svcID, port := range rem.Services {
				remote, ok := remotes[svcID]
				if !ok {
					continue
				}
				effPort := port
				if effPort == "" {
					effPort = remote.Port
				}
				params := map[string]string{"host": baseHost, "port": effPort}
				for envName, tpl := range remote.Env {
					r.Envs[envName] = InterpolateEnv(tpl, params)
				}
			}
		}
	}

	if profileName == "" || profileName == "default" {
		if c.DefaultProfile != "" && c.DefaultProfile != "default" && c.Profiles != nil {
			if prof, ok := c.Profiles[c.DefaultProfile]; ok {
				applyProfile(r, prof)
				r.Name = c.DefaultProfile
			}
		}
		if r.Name == "" {
			r.Name = "default"
		}
		r.Arch = qemu.NormalizeArch(r.Arch)
		r.HomeVolume = normalizeHomeVolume(r.HomeVolume, c.wsRoot)
		return r, nil
	}

	if c.Profiles == nil {
		return nil, fmt.Errorf("profile '%s' not found: no profiles defined", profileName)
	}

	prof, ok := c.Profiles[profileName]
	if !ok {
		return nil, fmt.Errorf("profile '%s' not found in configuration", profileName)
	}

	applyProfile(r, prof)
	r.Arch = qemu.NormalizeArch(r.Arch)
	r.HomeVolume = normalizeHomeVolume(r.HomeVolume, c.wsRoot)
	return r, nil
}

// normalizeHomeVolume canonicalizes a resolved home_volume: "engine" stays,
// anything blank takes the default (dir mode under the workspace root), and
// a path is resolved against the workspace root when relative. Without a
// workspace root — profiles built straight from DefaultConfig() without a
// Load, i.e. tests — a blank stays blank so HomeVolumeDir keeps reporting
// engine mode instead of anchoring the volume at the process cwd.
func normalizeHomeVolume(v, wsRoot string) string {
	switch v {
	case HomeVolumeEngine:
		return HomeVolumeEngine
	case "", DefaultHomeVolumeDir:
		if wsRoot == "" {
			return ""
		}
		return ResolveFilePath(DefaultHomeVolumeDir, wsRoot)
	}
	return ResolveFilePath(v, wsRoot)
}

// HomeVolumeDir returns the absolute directory backing the home volume when
// home data is stored in the workspace (or wherever home_volume points), or
// "" when the home is an engine-managed named volume. Callers gate on
// HomeMode: only home_mode = "isolated" has a home volume at all.
func (p *ResolvedProfile) HomeVolumeDir() string {
	if p.HomeVolume == "" || p.HomeVolume == HomeVolumeEngine {
		return ""
	}
	return filepath.Join(p.HomeVolume, HomeVolumeName(p.ContainerName))
}

func applyProfile(r *ResolvedProfile, p ProfileConfig) {
	if p.OS != "" {
		r.OS = p.OS
	}
	if p.Arch != "" {
		r.Arch = p.Arch
	}
	if p.Runtime != "" {
		r.Runtime = p.Runtime
	}
	if p.RuntimeBin != "" {
		r.RuntimeBin = p.RuntimeBin
	}
	if p.GuiMode != "" {
		r.GuiMode = p.GuiMode
	}
	if p.HomeMode != "" {
		r.HomeMode = p.HomeMode
	}
	if p.HomeVolume != "" {
		r.HomeVolume = p.HomeVolume
	}
	if p.NetworkMode != "" {
		r.NetworkMode = p.NetworkMode
	}
	if p.ShareRuntime != "" {
		r.ShareRuntime = p.ShareRuntime
	}
	if p.NestedContainerMode != "" {
		r.NestedContainerMode = p.NestedContainerMode
	}
	if p.Recreate != "" {
		r.Recreate = p.Recreate
	}
	if p.UpdateOnCreate != nil {
		r.UpdateOnCreate = *p.UpdateOnCreate
	}
	if p.UpdateCommand != nil {
		r.UpdateCommand = CommandSlice(p.UpdateCommand)
	}
	if len(p.Ports) > 0 {
		r.Ports = append([]string{}, p.Ports...)
	}
	if p.ShmSize != "" {
		r.ShmSize = p.ShmSize
	}
	if p.PidsLimit > 0 {
		r.PidsLimit = p.PidsLimit
	}
	if p.ContainerName != "" {
		r.ContainerName = p.ContainerName
	}
	if p.ImageName != "" {
		r.ImageName = p.ImageName
	}
	if p.Terminal != "" {
		r.Terminal = p.Terminal
	}
	if p.Shell != "" {
		r.Shell = p.Shell
	}
	if p.QemuMode != "" {
		r.QemuMode = p.QemuMode
	}
	if p.Containerfile != "" {
		r.Containerfile = p.Containerfile
	}
	if p.PackagesFile != "" {
		r.PackagesFile = p.PackagesFile
	}
	if p.Entrypoint != "" {
		r.Entrypoint = p.Entrypoint
	}
	if p.BuildContext != "" {
		r.BuildContext = p.BuildContext
	}
	if len(p.Mounts) > 0 {
		r.Mounts = append(r.Mounts, p.Mounts...)
	}
	for k, v := range p.Envs {
		r.Envs[k] = v
	}
	if len(p.Services) > 0 {
		r.Services = make(map[string]ServiceConfig)
		for k, v := range p.Services {
			r.Services[k] = v
		}
	}
	if p.Sandbox != "" {
		r.Sandbox = p.Sandbox
	}
	if p.Exposure != "" {
		r.Exposure = p.Exposure
	}
	if len(p.Uses) > 0 {
		r.Uses = append([]string{}, p.Uses...)
	}
}

// ResolveFilePath resolves a path against workspaceRoot if relative, or returns it directly if absolute.
func ResolveFilePath(path, workspaceRoot string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	if filepath.IsAbs(path) {
		return path
	}
	if workspaceRoot != "" {
		return filepath.Join(workspaceRoot, path)
	}
	cwd, err := os.Getwd()
	if err == nil {
		return filepath.Join(cwd, path)
	}
	return path
}

// ParseMountSpec converts a "src:dst" or "src:dst:options" string into a MountSpec.
func ParseMountSpec(raw string) (MountSpec, error) {
	parts := strings.Split(raw, ":")
	if len(parts) < 2 {
		return MountSpec{}, errors.New("mount specification must be in format 'source:target' or 'source:target:options'")
	}
	m := MountSpec{
		Source: parts[0],
		Target: parts[1],
	}
	if len(parts) >= 3 {
		m.Options = strings.Join(parts[2:], ":")
	}
	return m, nil
}

// DefaultVolumeHelperImage backs up and restores volumes when the engine
// cannot read the mountpoint directly. Overridable via
// [defaults] volume_helper_image for registry-restricted environments.
const DefaultVolumeHelperImage = "docker.io/library/alpine:3.20"

// DefaultBorgSidecarImage backs up [backup].target = "sidecar": a dedicated
// image carrying borg/borgmatic/rclone so backups never depend on the
// workspace image's package list (or on the dev container even running).
// A local tag — it is built from the embedded
// templates/images/kvm/backup-tools on first use, not pulled; override with
// [backup].image for a pre-built registry image in restricted environments.
const DefaultBorgSidecarImage = "backup-tools:latest"

// WarnDeprecationsOnce prints the config's collected deprecation notes for
// keys not yet warned about in this workspace (persisted in
// .ws/deprecation-warnings.json so a note appears exactly once), and
// returns the notes shown. ws config migrate clears the store.
func WarnDeprecationsOnce(wsRoot string, notes []string) []string {
	if len(notes) == 0 {
		return nil
	}
	shown := make([]string, 0, len(notes))
	for _, n := range notes {
		if warnSeen(wsRoot, n) {
			continue
		}
		fmt.Fprintln(os.Stderr, n)
		shown = append(shown, n)
		warnMark(wsRoot, n)
	}
	return shown
}

// deprecationStorePath is the per-workspace seen-notes file.
func deprecationStorePath(wsRoot string) string {
	if wsRoot == "" {
		return ""
	}
	return filepath.Join(wsRoot, ".ws", "deprecation-warnings.json")
}

func loadWarned(wsRoot string) map[string]bool {
	path := deprecationStorePath(wsRoot)
	if path == "" {
		return map[string]bool{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]bool{}
	}
	var list []string
	if json.Unmarshal(data, &list) != nil {
		return map[string]bool{}
	}
	seen := make(map[string]bool, len(list))
	for _, k := range list {
		seen[k] = true
	}
	return seen
}

func warnSeen(wsRoot, note string) bool {
	return loadWarned(wsRoot)[note]
}

func warnMark(wsRoot, note string) {
	path := deprecationStorePath(wsRoot)
	if path == "" {
		return
	}
	seen := loadWarned(wsRoot)
	if seen[note] {
		return
	}
	seen[note] = true
	list := make([]string, 0, len(seen))
	for k := range seen {
		list = append(list, k)
	}
	sort.Strings(list)
	if data, err := json.MarshalIndent(list, "", "  "); err == nil {
		_ = os.MkdirAll(filepath.Dir(path), 0755)
		_ = os.WriteFile(path, append(data, '\n'), 0644)
	}
}

// ClearDeprecationStore removes the per-workspace seen-notes file (used by
// ws config migrate after a successful --write).
func ClearDeprecationStore(wsRoot string) {
	if path := deprecationStorePath(wsRoot); path != "" {
		_ = os.Remove(path)
	}
}
