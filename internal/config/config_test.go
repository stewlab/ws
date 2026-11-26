package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"ws/internal/qemu"
)

// TestReferenceProfilesMatch keeps the built-in profile set and the shipped
// reference config (templates/config.toml) identical. The two are maintained
// by hand in different files; a profile added to one but not the other
// strands half its users (missing from `ws run <name>` in fresh workspaces,
// or documented but unavailable after `ws template export config`).
func TestReferenceProfilesMatch(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "templates", "config.toml"))
	if err != nil {
		t.Fatalf("reading templates/config.toml: %v", err)
	}
	var ref Config
	if err := toml.Unmarshal(data, &ref); err != nil {
		t.Fatalf("parsing templates/config.toml: %v", err)
	}
	builtIn := DefaultConfig().Profiles

	for name, want := range ref.Profiles {
		got, ok := builtIn[name]
		if !ok {
			t.Errorf("profile %q is in templates/config.toml but not in DefaultConfig()", name)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("profile %q drifted:\n  DefaultConfig():      %+v\n  templates/config.toml: %+v", name, got, want)
		}
	}
	for name := range builtIn {
		if _, ok := ref.Profiles[name]; !ok {
			t.Errorf("profile %q is in DefaultConfig() but not in templates/config.toml", name)
		}
	}
}

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Version != "1" {
		t.Errorf("expected version '1', got %s", cfg.Version)
	}
	// ubuntu: multi-arch (native arm64 on Apple Silicon) and the production
	// default — arch is x86_64-only in container registries and would run
	// every new user under qemu on arm64 hosts.
	if cfg.Defaults.OS != "ubuntu" {
		t.Errorf("expected default os 'ubuntu', got %s", cfg.Defaults.OS)
	}
	if cfg.Defaults.GuiMode != "none" {
		t.Errorf("expected default gui_mode 'none', got %s", cfg.Defaults.GuiMode)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config validation failed: %v", err)
	}
}

func TestResolveProfile(t *testing.T) {
	cfg := DefaultConfig()

	// Default profile
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatalf("failed to resolve default profile: %v", err)
	}
	if prof.OS != "ubuntu" {
		t.Errorf("expected OS 'ubuntu', got %s", prof.OS)
	}

	// Ubuntu profile
	ubuntuProf, err := cfg.Resolve("ubuntu")
	if err != nil {
		t.Fatalf("failed to resolve ubuntu profile: %v", err)
	}
	if ubuntuProf.OS != "ubuntu" {
		t.Errorf("expected distro 'ubuntu', got %s", ubuntuProf.OS)
	}
	if ubuntuProf.GuiMode != "labwc" {
		t.Errorf("expected gui_mode 'labwc', got %s", ubuntuProf.GuiMode)
	}

	// Non-existent profile
	if _, err := cfg.Resolve("non-existent"); err == nil {
		t.Errorf("expected error for non-existent profile, got nil")
	}
}

func TestResolveProfileDefaultsPorts(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Defaults.Ports = []string{"2284:2284", "4284:4284"}

	// The default profile returns before applyProfile runs, so [defaults]
	// ports must already seed ResolvedProfile.Ports — otherwise the
	// template server profile's port list silently never reaches the
	// builder's port publishing.
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	if len(prof.Ports) != 2 {
		t.Errorf("expected [defaults] ports to seed the profile, got %v", prof.Ports)
	}

	// A profile-level ports list replaces the defaults.
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]ProfileConfig{}
	}
	cfg.Profiles["custom"] = ProfileConfig{Ports: []string{"9999:9999"}}
	custom, err := cfg.Resolve("custom")
	if err != nil {
		t.Fatal(err)
	}
	if len(custom.Ports) != 1 || custom.Ports[0] != "9999:9999" {
		t.Errorf("expected profile ports to replace defaults, got %v", custom.Ports)
	}
}

func TestResolveFilePath(t *testing.T) {
	ws := "/workspace"
	// Absolute path
	if got := ResolveFilePath("/custom/file", ws); got != "/custom/file" {
		t.Errorf("expected '/custom/file', got %s", got)
	}
	// Relative path
	if got := ResolveFilePath("container/Containerfile", ws); got != "/workspace/container/Containerfile" {
		t.Errorf("expected '/workspace/container/Containerfile', got %s", got)
	}
}

func TestSaveAndLoad(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "ws-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	cfgPath := filepath.Join(tmpDir, "config.toml")
	cfg := DefaultConfig()
	cfg.Defaults.OS = "fedora"

	if err := cfg.Save(cfgPath); err != nil {
		t.Fatalf("failed to save config: %v", err)
	}

	loaded, err := Load(cfgPath, tmpDir)
	if err != nil {
		t.Fatalf("failed to load saved config: %v", err)
	}

	if loaded.Defaults.OS != "fedora" {
		t.Errorf("expected os 'fedora', got %s", loaded.Defaults.OS)
	}
	if loaded.Defaults.Distro != "fedora" {
		t.Errorf("expected the legacy distro alias to resolve to 'fedora', got %s", loaded.Defaults.Distro)
	}
	// The saved file must use the canonical os key and never the legacy
	// distro key.
	saved, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "distro") {
		t.Errorf("saved config still contains the legacy distro key:\n%s", saved)
	}
}

func TestLoadNestedContainerModeAliases(t *testing.T) {
	tests := []struct {
		name    string
		content string
		profile string
		want    string
	}{
		{"default", "", "default", "off"},
		{"legacy default", "[defaults]\npodman_mode = 'nested'\n", "default", "nested"},
		{"canonical takes precedence", "[defaults]\nnested_container_mode = 'off'\npodman_mode = 'nested'\n", "default", "off"},
		{"legacy profile", "[profiles.work]\npodman_mode = 'shared'\n", "work", "shared"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			if err := os.WriteFile(path, []byte(tt.content), 0644); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(path, dir)
			if err != nil {
				t.Fatal(err)
			}
			prof, err := cfg.Resolve(tt.profile)
			if err != nil {
				t.Fatal(err)
			}
			if prof.NestedContainerMode != tt.want {
				t.Fatalf("loaded mode = %q, want %q", prof.NestedContainerMode, tt.want)
			}
			if err := cfg.Save(path); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(saved), "podman_mode") {
				t.Fatalf("saved legacy key: %s", saved)
			}
			loaded, err := Load(path, dir)
			if err != nil {
				t.Fatal(err)
			}
			prof, err = loaded.Resolve(tt.profile)
			if err != nil {
				t.Fatal(err)
			}
			if prof.NestedContainerMode != tt.want {
				t.Fatalf("round-trip mode = %q, want %q", prof.NestedContainerMode, tt.want)
			}
		})
	}
}

// Regression (integration campaign, beta blocker): a legacy-only
// `[defaults] distro` must be PROMOTED into OS, not silently overwritten by
// the seeded 'arch' default — `ws config migrate --write` used to bake that
// corruption into the file and the user's chosen OS was lost.
func TestLoadPromotesLegacyDistro(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[defaults]\ndistro = 'ubuntu'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	if prof.OS != "ubuntu" {
		t.Fatalf("legacy distro not promoted: OS = %q, want %q", prof.OS, "ubuntu")
	}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "os = 'ubuntu'") {
		t.Fatalf("saved config must carry the promoted value, got: %s", saved)
	}
	if strings.Contains(string(saved), "distro") {
		t.Fatalf("saved config must drop the deprecated key, got: %s", saved)
	}
}

func TestLoadRejectsInvalidLegacyNestedMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid.toml")
	if err := os.WriteFile(path, []byte("[defaults]\npodman_mode = 'invalid'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, dir); err == nil {
		t.Fatal("invalid legacy nested mode was accepted")
	}
}

func TestParseMountSpec(t *testing.T) {
	tests := []struct {
		input       string
		expectedSrc string
		expectedDst string
		expectedOpt string
		shouldErr   bool
	}{
		{"/host:/container", "/host", "/container", "", false},
		{"/host:/container:ro", "/host", "/container", "ro", false},
		{"/host:/container:ro,Z", "/host", "/container", "ro,Z", false},
		{"invalid", "", "", "", true},
	}

	for _, tc := range tests {
		m, err := ParseMountSpec(tc.input)
		if tc.shouldErr {
			if err == nil {
				t.Errorf("expected error for %s, got nil", tc.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("unexpected error for %s: %v", tc.input, err)
			continue
		}
		if m.Source != tc.expectedSrc || m.Target != tc.expectedDst || m.Options != tc.expectedOpt {
			t.Errorf("for %s, got %+v", tc.input, m)
		}
	}
}

func TestValidateProfilesAreChecked(t *testing.T) {
	cfg := DefaultConfig()
	// A typo in a rarely-used profile must fail validation at load time,
	// not when the profile is finally invoked.
	cfg.Profiles["broken"] = ProfileConfig{OS: "debian"}
	if err := cfg.Validate(); err == nil {
		t.Errorf("expected validation error for invalid profile os")
	}

	cfg2 := DefaultConfig()
	cfg2.Profiles["broken-gui"] = ProfileConfig{GuiMode: "gnome"}
	if err := cfg2.Validate(); err == nil {
		t.Errorf("expected validation error for invalid profile gui_mode")
	}
}

func TestLoadRejectsInvalidProfile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
version = "1"
default_profile = "default"

[profiles.typos]
distro = "debian"
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, dir); err == nil {
		t.Errorf("expected load to fail for config with invalid profile")
	}
}

func TestOSAliasAndFreeBSDValidation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Defaults.OS = "freebsd"
	cfg.Defaults.Runtime = "nerdctl"

	if err := cfg.Validate(); err != nil {
		t.Fatalf("validation failed for freebsd + nerdctl: %v", err)
	}

	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatalf("failed to resolve default: %v", err)
	}
	if prof.OS != "freebsd" {
		t.Errorf("expected OS 'freebsd', got %s", prof.OS)
	}
	if prof.Runtime != "nerdctl" {
		t.Errorf("expected Runtime 'nerdctl', got %s", prof.Runtime)
	}
}

func TestMultipleProfilesInheritanceAndOverrides(t *testing.T) {
	tmpDir := t.TempDir()
	tomlPath := filepath.Join(tmpDir, "config.toml")

	content := `
version = "1"
default_profile = "workstation"

[defaults]
os = "arch"
runtime = "auto"
gui_mode = "sway"
home_mode = "isolated"
network_mode = "private"
shm_size = "4g"
pids_limit = 4096
terminal = "alacritty"

[defaults.hardware]
gpu = true
audio = true
kvm = false

[[defaults.mounts]]
source = "~/.config/nvim"
target = "~/.config/nvim"
options = "ro"

[defaults.envs]
GLOBAL_ENV = "active"

[profiles.workstation]
container_name = "ws-workstation"
shm_size = "8g"

[profiles.ubuntu-ci]
os = "ubuntu"
gui_mode = "none"
home_mode = "none"
runtime = "docker"
container_name = "ws-ubuntu-headless"
shell = "/bin/bash"

[profiles.fedora-wayland]
os = "fedora"
gui_mode = "labwc"
runtime = "podman"
terminal = "foot"
container_name = "ws-fedora-lab"

[profiles.alpine-quick]
os = "alpine"
gui_mode = "cage"
runtime = "spod"
home_mode = "host"
container_name = "ws-alpine-quick"

[profiles.custom-engine]
os = "arch"
runtime = "podman:/usr/local/bin/custom-podman"
runtime_bin = "/usr/local/bin/custom-podman"
container_name = "ws-custom-engine"
`

	if err := os.WriteFile(tomlPath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write test config: %v", err)
	}

	cfg, err := Load(tomlPath, tmpDir)
	if err != nil {
		t.Fatalf("failed to load multi-profile config: %v", err)
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("validation failed for multi-profile config: %v", err)
	}

	// 1. Verify default profile pointer resolution ("workstation")
	profDefault, err := cfg.Resolve("default")
	if err != nil {
		t.Fatalf("failed to resolve default: %v", err)
	}
	if profDefault.Name != "workstation" {
		t.Errorf("expected default profile name 'workstation', got %s", profDefault.Name)
	}
	if profDefault.ContainerName != "ws-workstation" {
		t.Errorf("expected container_name 'ws-workstation', got %s", profDefault.ContainerName)
	}
	if profDefault.ShmSize != "8g" {
		t.Errorf("expected overridden shm_size '8g', got %s", profDefault.ShmSize)
	}
	if profDefault.Terminal != "alacritty" {
		t.Errorf("expected inherited terminal 'alacritty', got %s", profDefault.Terminal)
	}
	if profDefault.Envs["GLOBAL_ENV"] != "active" {
		t.Errorf("expected inherited GLOBAL_ENV, got %s", profDefault.Envs["GLOBAL_ENV"])
	}

	// 2. Verify ubuntu-ci profile
	profUbuntu, err := cfg.Resolve("ubuntu-ci")
	if err != nil {
		t.Fatalf("failed to resolve ubuntu-ci: %v", err)
	}
	if profUbuntu.OS != "ubuntu" {
		t.Errorf("expected OS 'ubuntu', got %s", profUbuntu.OS)
	}
	if profUbuntu.GuiMode != "none" {
		t.Errorf("expected gui_mode 'none', got %s", profUbuntu.GuiMode)
	}
	if profUbuntu.HomeMode != "none" {
		t.Errorf("expected home_mode 'none', got %s", profUbuntu.HomeMode)
	}
	if profUbuntu.Runtime != "docker" {
		t.Errorf("expected runtime 'docker', got %s", profUbuntu.Runtime)
	}
	if profUbuntu.ContainerName != "ws-ubuntu-headless" {
		t.Errorf("expected container_name 'ws-ubuntu-headless', got %s", profUbuntu.ContainerName)
	}
	if profUbuntu.Shell != "/bin/bash" {
		t.Errorf("expected shell '/bin/bash', got %s", profUbuntu.Shell)
	}

	// 3. Verify fedora-wayland profile
	profFedora, err := cfg.Resolve("fedora-wayland")
	if err != nil {
		t.Fatalf("failed to resolve fedora-wayland: %v", err)
	}
	if profFedora.OS != "fedora" || profFedora.GuiMode != "labwc" || profFedora.Runtime != "podman" {
		t.Errorf("unexpected fedora profile: %+v", profFedora)
	}

	// 4. Verify alpine-quick profile
	profAlpine, err := cfg.Resolve("alpine-quick")
	if err != nil {
		t.Fatalf("failed to resolve alpine-quick: %v", err)
	}
	if profAlpine.OS != "alpine" || profAlpine.GuiMode != "cage" || profAlpine.HomeMode != "host" {
		t.Errorf("unexpected alpine profile: %+v", profAlpine)
	}

	// 5. Verify custom-engine profile
	profCustom, err := cfg.Resolve("custom-engine")
	if err != nil {
		t.Fatalf("failed to resolve custom-engine: %v", err)
	}
	if profCustom.RuntimeBin != "/usr/local/bin/custom-podman" {
		t.Errorf("expected runtime_bin '/usr/local/bin/custom-podman', got %s", profCustom.RuntimeBin)
	}
}

func TestEnsureGitignore(t *testing.T) {
	tmpDir := t.TempDir()
	wsDir := filepath.Join(tmpDir, ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}

	EnsureGitignore(wsDir)

	giPath := filepath.Join(wsDir, ".gitignore")
	data, err := os.ReadFile(giPath)
	if err != nil {
		t.Fatalf("expected .gitignore to be created in %s, got err: %v", wsDir, err)
	}
	content := string(data)
	if !strings.Contains(content, "logs/") || !strings.Contains(content, "*.log") {
		t.Errorf("expected .gitignore to contain 'logs/' and '*.log', got:\n%s", content)
	}
	// The workspace token is a live secret: it must be ignored by default.
	if !strings.Contains(content, "\ntoken\n") || !strings.Contains(content, "\nbackups/\n") {
		t.Errorf("expected .gitignore to ignore token and backups/, got:\n%s", content)
	}

	// Calling again should not overwrite or error
	EnsureGitignore(wsDir)
	after, _ := os.ReadFile(giPath)
	if string(after) != content {
		t.Errorf("second call must be a no-op, but .gitignore changed:\n%s", after)
	}
}

func TestEnsureGitignoreMergesExisting(t *testing.T) {
	wsDir := filepath.Join(t.TempDir(), ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	// A pre-existing, user-customized file that predates the token entry.
	custom := "# my own notes\nsecret.db\nlogs/\n"
	giPath := filepath.Join(wsDir, ".gitignore")
	if err := os.WriteFile(giPath, []byte(custom), 0644); err != nil {
		t.Fatal(err)
	}

	EnsureGitignore(wsDir)

	data, err := os.ReadFile(giPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, want := range []string{"# my own notes", "secret.db", "token", "backups/", "local.lua"} {
		if !strings.Contains(content, want) {
			t.Errorf("merged .gitignore missing %q:\n%s", want, content)
		}
	}
	if strings.Count(content, "logs/") != 1 {
		t.Errorf("existing entries must not be duplicated:\n%s", content)
	}

	// Second pass is a no-op.
	before := content
	EnsureGitignore(wsDir)
	again, _ := os.ReadFile(giPath)
	if string(again) != before {
		t.Errorf("second merge pass changed the file:\n%s", again)
	}
}

func TestDefaultContainerName(t *testing.T) {
	cases := map[string]string{
		"/home/dev/myproject":      "ws-myproject",
		"/home/dev/my.app":         "ws-my.app",
		"/home/dev/weird name!":    "ws-weird-name",
		"/home/dev/trailing---x--": "ws-trailing---x",
	}
	for dir, want := range cases {
		if got := DefaultContainerName(dir); got != want {
			t.Errorf("DefaultContainerName(%q) = %q, want %q", dir, got, want)
		}
	}
	// The engine requires the first character to be alphanumeric; the ws-
	// prefix guarantees that for any directory name.
	got := DefaultContainerName("/anywhere/.hidden")
	if got[0] != 'w' {
		t.Errorf("name must start alphanumeric: %q", got)
	}
}

// OCI repository names must be lowercase even though container names accept
// uppercase, so an uppercase directory must not leak into the image tag.
func TestDefaultImageNameLowercases(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "HomeLab")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := DefaultImageName(dir), "ws-homelab:latest"; got != want {
		t.Errorf("DefaultImageName(%q) = %q, want %q", dir, got, want)
	}
}

// A bare config.toml at the workspace root must not be discovered; other
// tools use that name, and ws configuration lives in .ws/config.toml.
func TestLoadIgnoresRootConfigToml(t *testing.T) {
	dir := t.TempDir()
	content := `
version = "1"
default_profile = "default"

[profiles.default]
os = "fedora"
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load("", dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LoadedPath != "" {
		t.Fatalf("loaded %q; a root config.toml must be ignored", cfg.LoadedPath)
	}
	if _, ok := cfg.Profiles["default"]; ok {
		t.Fatal("a root config.toml leaked into the loaded configuration")
	}
}

func TestValidateRejectsUnrunnableCombos(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(cfg *Config)
	}{
		{
			"alpine labwc",
			func(cfg *Config) { cfg.Defaults.OS = "alpine"; cfg.Defaults.GuiMode = "labwc" },
		},
		{
			"freebsd sway",
			func(cfg *Config) { cfg.Defaults.OS = "freebsd"; cfg.Defaults.GuiMode = "sway" },
		},
		{
			"alpine nested",
			func(cfg *Config) { cfg.Defaults.OS = "alpine"; cfg.Defaults.NestedContainerMode = "nested" },
		},
		{
			"profile freebsd cage",
			func(cfg *Config) {
				cfg.Profiles["gui"] = ProfileConfig{OS: "freebsd", GuiMode: "cage"}
			},
		},
		{
			"invalid recreate",
			func(cfg *Config) { cfg.Defaults.Recreate = "sometimes" },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tc.mutate(cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatal("Validate accepted an unrunnable combination")
			}
		})
	}

	// The built-in profiles must all survive their own validation.
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatalf("default config no longer validates: %v", err)
	}
}

func TestEnsureGitignoreIncludesLuaArtifacts(t *testing.T) {
	wsDir := filepath.Join(t.TempDir(), ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	EnsureGitignore(wsDir)
	data, err := os.ReadFile(filepath.Join(wsDir, ".gitignore"))
	if err != nil {
		t.Fatalf("reading .gitignore: %v", err)
	}
	for _, entry := range []string{"run-state.json", "state.json", "local.lua"} {
		if !strings.Contains(string(data), entry) {
			t.Errorf("expected .gitignore to contain %q, got:\n%s", entry, data)
		}
	}
}

func TestConfig_SecurityAndDefaultsPrecedence(t *testing.T) {
	// Case 1: [security] takes effect when [defaults] is unset
	tomlData1 := `
version = "1"
default_profile = "default"

[security]
default_exposure = "lan"
sandbox = "permissive"
`
	tmpDir := t.TempDir()
	cfgPath1 := filepath.Join(tmpDir, "config1.toml")
	if err := os.WriteFile(cfgPath1, []byte(tomlData1), 0644); err != nil {
		t.Fatal(err)
	}
	loaded1, err := Load(cfgPath1, tmpDir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	prof1, err := loaded1.Resolve("default")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if prof1.Exposure != "lan" {
		t.Errorf("expected prof.Exposure to be 'lan' from [security], got %q", prof1.Exposure)
	}
	if prof1.Sandbox != "permissive" {
		t.Errorf("expected prof.Sandbox to be 'permissive' from [security], got %q", prof1.Sandbox)
	}

	// Case 2: [defaults] overrides [security]
	tomlData2 := `
version = "1"
default_profile = "default"

[security]
default_exposure = "lan"
sandbox = "permissive"

[defaults]
exposure = "localhost"
sandbox = "standard"
`
	cfgPath2 := filepath.Join(tmpDir, "config2.toml")
	if err := os.WriteFile(cfgPath2, []byte(tomlData2), 0644); err != nil {
		t.Fatal(err)
	}
	loaded2, err := Load(cfgPath2, tmpDir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	prof2, err := loaded2.Resolve("default")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if prof2.Exposure != "localhost" {
		t.Errorf("expected prof.Exposure to be 'localhost' from [defaults], got %q", prof2.Exposure)
	}
	if prof2.Sandbox != "standard" {
		t.Errorf("expected prof.Sandbox to be 'standard' from [defaults], got %q", prof2.Sandbox)
	}

	// Case 3: Profile overrides [defaults] and [security]
	tomlData3 := `
version = "1"
default_profile = "custom"

[security]
default_exposure = "lan"
sandbox = "permissive"

[defaults]
exposure = "localhost"
sandbox = "standard"

[profiles.custom]
exposure = "lan"
sandbox = "strict"
`
	cfgPath3 := filepath.Join(tmpDir, "config3.toml")
	if err := os.WriteFile(cfgPath3, []byte(tomlData3), 0644); err != nil {
		t.Fatal(err)
	}
	loaded3, err := Load(cfgPath3, tmpDir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	prof3, err := loaded3.Resolve("custom")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if prof3.Exposure != "lan" {
		t.Errorf("expected prof.Exposure to be 'lan' from profile, got %q", prof3.Exposure)
	}
	if prof3.Sandbox != "strict" {
		t.Errorf("expected prof.Sandbox to be 'strict' from profile, got %q", prof3.Sandbox)
	}

	// Case 4: Save -> Load round-trip preserves security and custom profile
	savePath := filepath.Join(tmpDir, "saved_config.toml")
	if err := loaded3.Save(savePath); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	reloaded, err := Load(savePath, tmpDir)
	if err != nil {
		t.Fatalf("re-Load failed: %v", err)
	}
	reProf, err := reloaded.Resolve("custom")
	if err != nil {
		t.Fatalf("Resolve after save/load failed: %v", err)
	}
	if reProf.Exposure != "lan" || reProf.Sandbox != "strict" {
		t.Errorf("roundtrip mismatch: exposure=%q, sandbox=%q", reProf.Exposure, reProf.Sandbox)
	}
}

func TestConfigPreservesNativeArchOnLoadAndSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `version = "1"
default_profile = "default"

[defaults]
os = "ubuntu"
arch = "native"
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, dir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Defaults.Arch != "native" {
		t.Fatalf("cfg.Defaults.Arch = %q, want %q", cfg.Defaults.Arch, "native")
	}
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if want := qemu.HostArch(); prof.Arch != want {
		t.Fatalf("Resolve(default).Arch = %q, want host arch %q", prof.Arch, want)
	}
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "arch = 'native'") {
		t.Fatalf("saved config must preserve arch = 'native', got:\n%s", saved)
	}
}

func TestConfigProfileArchInheritance(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `version = "1"
default_profile = "default"

[defaults]
os = "ubuntu"
arch = "riscv64"

[profiles.child]
os = "ubuntu"
container_name = "ws-child"
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, dir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got := cfg.Profiles["child"].Arch; got != "" {
		t.Fatalf("omitted profile arch must stay empty on load, got %q", got)
	}
	prof, err := cfg.Resolve("child")
	if err != nil {
		t.Fatalf("Resolve(child) failed: %v", err)
	}
	if prof.Arch != "riscv64" {
		t.Fatalf("Resolve(child).Arch = %q, want inherited %q", prof.Arch, "riscv64")
	}
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	reloaded, err := Load(path, dir)
	if err != nil {
		t.Fatalf("re-Load failed: %v", err)
	}
	if got := reloaded.Profiles["child"].Arch; got != "" {
		t.Fatalf("saved omitted profile arch must stay empty, got %q", got)
	}
	reProf, err := reloaded.Resolve("child")
	if err != nil {
		t.Fatalf("re-Resolve(child) failed: %v", err)
	}
	if reProf.Arch != "riscv64" {
		t.Fatalf("re-Resolve(child).Arch = %q, want %q", reProf.Arch, "riscv64")
	}
}

func TestConfigNormalizesArchAliases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `version = "1"
default_profile = "default"

[defaults]
os = "ubuntu"
arch = "arm64"

[profiles.amd]
os = "ubuntu"
arch = "amd64"
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, dir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Defaults.Arch != "aarch64" {
		t.Fatalf("cfg.Defaults.Arch = %q, want aarch64", cfg.Defaults.Arch)
	}
	if cfg.Profiles["amd"].Arch != "x86_64" {
		t.Fatalf("cfg.Profiles[amd].Arch = %q, want x86_64", cfg.Profiles["amd"].Arch)
	}
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "arch = 'aarch64'") || !strings.Contains(string(saved), "arch = 'x86_64'") {
		t.Fatalf("saved config did not normalize aliases:\n%s", saved)
	}
}
