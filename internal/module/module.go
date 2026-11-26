package module

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/template"
)

// Definition represents a parsed module.toml file.
type Definition struct {
	Name            string                          `toml:"name" json:"name"`
	Description     string                          `toml:"description" json:"description"`
	Packages        []string                        `toml:"packages,omitempty" json:"packages,omitempty"`
	Requires        []string                        `toml:"requires,omitempty" json:"requires,omitempty"`
	Optional        []string                        `toml:"optional,omitempty" json:"optional,omitempty"`
	DefaultPort     string                          `toml:"default_port,omitempty" json:"default_port,omitempty"`
	DefaultExposure string                          `toml:"default_exposure,omitempty" json:"default_exposure,omitempty"`
	DataPaths       []string                        `toml:"data_paths,omitempty" json:"data_paths,omitempty"`
	Params          map[string]string               `toml:"params,omitempty" json:"params,omitempty"`
	Services        map[string]config.ServiceConfig `toml:"services,omitempty" json:"services,omitempty"`
	Tasks           map[string]config.TaskConfig    `toml:"tasks,omitempty" json:"tasks,omitempty"`
	Source          string                          `toml:"-" json:"source"` // "builtin", "user", "workspace"

	// Platforms restricts a module to GOOS values (e.g. ["linux"]); empty
	// means all platforms.
	Platforms []string `toml:"platforms,omitempty" json:"platforms,omitempty"`
	// RequiresFeatures lists runtime capabilities (e.g. ["kvm"]) checked at
	// enable time; enable fails with an actionable error when unsupported.
	RequiresFeatures []string `toml:"requires_features,omitempty" json:"requires_features,omitempty"`
	// PackagesOverrides maps a package-manager key (matching the OS
	// definition's package_manager) to package names that replace the
	// default Packages list for that manager.
	PackagesOverrides map[string][]string `toml:"packages_overrides,omitempty" json:"packages_overrides,omitempty"`
	// Remote declares the module's appliance port and the env vars to
	// inject on remotes ({{host}}/{{port}} interpolated), replacing the
	// legacy hard-coded per-module remote fields.
	Remote *RemoteSpec `toml:"remote,omitempty" json:"remote,omitempty"`
}

// RemoteSpec declares how a module is consumed across the LAN.
type RemoteSpec struct {
	Port string            `toml:"port,omitempty" json:"port,omitempty"`
	Env  map[string]string `toml:"env,omitempty" json:"env,omitempty"`
}

// Discover loads all available module definitions in priority order:
// 1. builtin (templates/modules/*/module.toml)
// 2. user (~/.config/ws/modules/*/module.toml)
// 3. workspace (.ws/modules/*/module.toml)
func Discover(wsRoot string) (map[string]Definition, error) {
	defs := make(map[string]Definition)

	// 1. Built-in embedded modules
	if template.TemplateFS != nil {
		entries, err := fs.ReadDir(template.TemplateFS, "templates/modules")
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				p := "templates/modules/" + e.Name() + "/module.toml"
				if data, rErr := fs.ReadFile(template.TemplateFS, p); rErr == nil {
					var d Definition
					if toml.Unmarshal(data, &d) == nil {
						if d.Name == "" {
							d.Name = e.Name()
						}
						d.Source = "builtin"
						defs[d.Name] = d
					}
				}
			}
		}
	}
	if len(defs) == 0 {
		for _, rel := range []string{"templates/modules", filepath.Join("..", "..", "templates", "modules")} {
			loadFromDir(rel, "builtin", defs)
			if len(defs) > 0 {
				break
			}
		}
	}

	// 2. User global modules (~/.config/ws/modules/*/module.toml)
	if home, err := os.UserHomeDir(); err == nil {
		loadFromDir(filepath.Join(home, ".config", "ws", "modules"), "user", defs)
	}

	// 3. Workspace local modules (.ws/modules/*/module.toml)
	if wsRoot != "" {
		loadFromDir(filepath.Join(wsRoot, ".ws", "modules"), "workspace", defs)
	}

	return defs, nil
}

func loadFromDir(baseDir, source string, defs map[string]Definition) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(baseDir, e.Name(), "module.toml")
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var d Definition
		if err := toml.Unmarshal(data, &d); err == nil {
			if d.Name == "" {
				d.Name = e.Name()
			}
			d.Source = source
			defs[d.Name] = d
		}
	}
}

// List returns sorted module definitions.
func List(wsRoot string) ([]Definition, error) {
	defs, err := Discover(wsRoot)
	if err != nil {
		return nil, err
	}
	var names []string
	for k := range defs {
		names = append(names, k)
	}
	sort.Strings(names)
	var out []Definition
	for _, n := range names {
		out = append(out, defs[n])
	}
	return out, nil
}

// ApplyToConfig expands enabled modules from cfg.Modules and profile Uses into cfg.Services, cfg.Tasks, and cfg.Backup.
func ApplyToConfig(wsRoot string, cfg *config.Config) error {
	if cfg == nil {
		return nil
	}
	defs, err := Discover(wsRoot)
	if err != nil {
		return err
	}

	if cfg.Services == nil {
		cfg.Services = make(map[string]config.ServiceConfig)
	}
	if cfg.Tasks == nil {
		cfg.Tasks = make(map[string]config.TaskConfig)
	}

	defaultExposure := cfg.Security.DefaultExposure
	if defaultExposure == "" {
		defaultExposure = "localhost"
	}

	// Determine active modules from cfg.Modules
	for modName, modCfg := range cfg.Modules {
		if modCfg.Enabled != nil && !*modCfg.Enabled {
			continue
		}
		def, ok := defs[modName]
		if !ok {
			continue
		}
		expandModuleInto(def, modCfg, defaultExposure, cfg)
	}

	// Also expand any modules referenced in profile Uses
	for profName, prof := range cfg.Profiles {
		if len(prof.Uses) == 0 {
			continue
		}
		if prof.Services == nil {
			prof.Services = make(map[string]config.ServiceConfig)
		}
		for _, modName := range prof.Uses {
			def, ok := defs[modName]
			if !ok {
				continue
			}
			modCfg := cfg.Modules[modName]
			exp := prof.Exposure
			if exp == "" {
				exp = defaultExposure
			}
			svcs, ports := resolveModuleServices(def, modCfg, exp)
			for sName, sc := range svcs {
				if _, exists := prof.Services[sName]; !exists {
					prof.Services[sName] = sc
				}
			}
			for _, p := range ports {
				if !containsString(prof.Ports, p) {
					prof.Ports = append(prof.Ports, p)
				}
			}
		}
		cfg.Profiles[profName] = prof
	}

	return nil
}

func expandModuleInto(def Definition, modCfg config.ModuleConfig, defaultExposure string, cfg *config.Config) {
	svcs, ports := resolveModuleServices(def, modCfg, defaultExposure)
	for sName, sc := range svcs {
		if existing, exists := cfg.Services[sName]; exists {
			// Explicit [services.<name>] in config.toml overrides module defaults
			cfg.Services[sName] = mergeServiceConfig(sc, existing)
		} else {
			cfg.Services[sName] = sc
		}
	}
	for _, p := range ports {
		if !containsString(cfg.Defaults.Ports, p) {
			cfg.Defaults.Ports = append(cfg.Defaults.Ports, p)
		}
	}
	for tName, tc := range def.Tasks {
		if _, exists := cfg.Tasks[tName]; !exists {
			cfg.Tasks[tName] = tc
		}
	}
	if pkgs := resolvePackages(def, packageManagerFor(cfg)); len(pkgs) > 0 {
		mergeModulePackagesIntoUpdateCommand(cfg, pkgs)
	}
}

// resolvePackages picks the package list for the active package manager:
// a PackagesOverrides entry wins, the default Packages list falls back.
func resolvePackages(def Definition, packageManager string) []string {
	if packageManager != "" {
		if pm, ok := def.PackagesOverrides[packageManager]; ok && len(pm) > 0 {
			return pm
		}
	}
	return def.Packages
}

// packageManagerFor reads the active OS's package manager; unknown OS or
// pre-module OS definitions return "" (default list).
func packageManagerFor(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	osID := cfg.Defaults.OS
	if osID == "" {
		osID = "arch"
	}
	if d, err := osinfo.Get(osID); err == nil {
		return d.PackageManager
	}
	return ""
}

// installBaseCmd returns the package-install prefix for a workspace's OS,
// derived from the OS definition's package manager instead of assuming
// pacman (the defaults are multi-arch now — ubuntu first).
func installBaseCmd(cfg *config.Config) string {
	pm := ""
	if def, err := osinfo.Get(cfg.Defaults.OS); err == nil {
		pm = def.PackageManager
	}
	switch pm {
	case "apt":
		return "sudo apt-get update && sudo apt-get install -y --no-install-recommends "
	case "dnf":
		return "sudo dnf install -y "
	case "apk":
		return "sudo apk add "
	default: // pacman or unknown
		return "sudo pacman -Syu --noconfirm --needed "
	}
}

func mergeModulePackagesIntoUpdateCommand(cfg *config.Config, pkgs []string) {
	if len(pkgs) == 0 {
		return
	}
	uStr, ok := cfg.Defaults.UpdateCommand.(string)
	if !ok || strings.TrimSpace(uStr) == "" {
		cfg.Defaults.UpdateCommand = installBaseCmd(cfg) + strings.Join(pkgs, " ")
		return
	}
	// Append only packages the existing command does not already name, when
	// the command looks like the same package manager's install line.
	looksLikeInstall := strings.Contains(uStr, "pacman -S") ||
		strings.Contains(uStr, "apt-get install") ||
		strings.Contains(uStr, "dnf install") ||
		strings.Contains(uStr, "apk add")
	if looksLikeInstall {
		fields := strings.Fields(uStr)
		existing := make(map[string]bool, len(fields))
		for _, f := range fields {
			existing[f] = true
		}
		var missing []string
		for _, p := range pkgs {
			if p != "" && !existing[p] {
				missing = append(missing, p)
				existing[p] = true
			}
		}
		if len(missing) > 0 {
			cfg.Defaults.UpdateCommand = uStr + " " + strings.Join(missing, " ")
		}
	}
}

func resolveModuleServices(def Definition, modCfg config.ModuleConfig, defaultExposure string) (map[string]config.ServiceConfig, []string) {
	params := make(map[string]string)
	for k, v := range def.Params {
		params[k] = v
	}
	for k, v := range modCfg.Params {
		params[k] = v
	}
	if modCfg.Port != "" {
		params["port"] = modCfg.Port
	}
	if params["port"] == "" && def.DefaultPort != "" {
		params["port"] = def.DefaultPort
	}

	// Exposure precedence:
	// 1. Explicit module override (modCfg.Exposure or modCfg.Params["exposure"])
	// 2. Global workspace exposure (defaultExposure)
	// 3. Module definition default (def.DefaultExposure or def.Params["exposure"])
	// 4. Fallback "localhost"
	exposure := "localhost"
	if def.DefaultExposure != "" {
		exposure = def.DefaultExposure
	}
	if def.Params != nil && def.Params["exposure"] != "" {
		exposure = def.Params["exposure"]
	}
	if defaultExposure != "" {
		exposure = defaultExposure
	}
	if modCfg.Params != nil && modCfg.Params["exposure"] != "" {
		exposure = modCfg.Params["exposure"]
	}
	if modCfg.Exposure != "" {
		exposure = modCfg.Exposure
	}
	params["exposure"] = exposure

	bindAddr := "127.0.0.1"
	if exposure == "lan" {
		bindAddr = "0.0.0.0"
	}
	if modCfg.BindIP != "" {
		bindAddr = modCfg.BindIP
	}
	params["bind_addr"] = bindAddr

	outSvcs := make(map[string]config.ServiceConfig, len(def.Services))
	var ports []string

	for sName, sc := range def.Services {
		resolved := sc
		resolved.Description = interpolate(sc.Description, params)
		resolved.Port = interpolate(sc.Port, params)
		resolved.Protocol = interpolate(sc.Protocol, params)
		resolved.Exposure = interpolate(sc.Exposure, params)
		if resolved.Exposure == "" {
			resolved.Exposure = exposure
		}
		resolved.BindIP = modCfg.BindIP
		resolved.AccessURL = interpolate(sc.AccessURL, params)
		resolved.HealthURL = interpolate(sc.HealthURL, params)

		// Interpolate Command. {{port}} and {{bind_addr}} stay as
		// placeholders: the service engine re-substitutes them per network
		// mode and, for HTTP modules behind the auth proxy, remaps {{port}}
		// to the proxy's ephemeral upstream — a concrete port baked here
		// would make the service bind the proxy's own public listener and
		// die with "address already in use".
		execParams := make(map[string]string, len(params))
		for k, v := range params {
			if k == "port" || k == "bind_addr" {
				continue
			}
			execParams[k] = v
		}
		cmdSlice := config.CommandSlice(sc.Command)
		if modCfg.Command != nil {
			cmdSlice = config.CommandSlice(modCfg.Command)
		}
		for i := range cmdSlice {
			cmdSlice[i] = interpolate(cmdSlice[i], execParams)
		}
		resolved.Command = cmdSlice

		// Interpolate Env (same placeholder contract as Command: a daemon
		// told its port via env must learn the remapped one).
		envMap := make(map[string]string)
		for k, v := range sc.Env {
			envMap[k] = interpolate(v, execParams)
		}
		for k, v := range modCfg.Env {
			envMap[k] = interpolate(v, execParams)
		}
		resolved.Env = envMap

		// Data paths
		var dPaths []string
		sourcePaths := sc.DataPaths
		if len(sourcePaths) == 0 {
			sourcePaths = def.DataPaths
		}
		if len(modCfg.DataPaths) > 0 {
			sourcePaths = modCfg.DataPaths
		}
		for _, dp := range sourcePaths {
			dPaths = append(dPaths, interpolate(dp, params))
		}
		resolved.DataPaths = dPaths

		outSvcs[sName] = resolved
		if resolved.Port != "" {
			ports = append(ports, fmt.Sprintf("%s:%s", resolved.Port, resolved.Port))
		}
	}
	return outSvcs, ports
}

func mergeServiceConfig(base, override config.ServiceConfig) config.ServiceConfig {
	out := base
	if override.Description != "" {
		out.Description = override.Description
	}
	if override.Command != nil {
		out.Command = override.Command
	}
	if override.Port != "" {
		out.Port = override.Port
	}
	if override.Protocol != "" {
		out.Protocol = override.Protocol
	}
	if override.Exposure != "" {
		out.Exposure = override.Exposure
	}
	if override.BindIP != "" {
		out.BindIP = override.BindIP
	}
	if override.WorkDir != "" {
		out.WorkDir = override.WorkDir
	}
	if override.User != "" {
		out.User = override.User
	}
	if override.AccessURL != "" {
		out.AccessURL = override.AccessURL
	}
	if override.HealthURL != "" {
		out.HealthURL = override.HealthURL
	}
	if override.AutoStart != nil {
		out.AutoStart = override.AutoStart
	}
	if len(override.DataPaths) > 0 {
		out.DataPaths = override.DataPaths
	}
	if len(override.DependsOn) > 0 {
		out.DependsOn = override.DependsOn
	}
	if len(override.Env) > 0 {
		if out.Env == nil {
			out.Env = make(map[string]string)
		}
		for k, v := range override.Env {
			out.Env[k] = v
		}
	}
	return out
}

func interpolate(s string, params map[string]string) string {
	out := s
	for k, v := range params {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
		out = strings.ReplaceAll(out, "{{params."+k+"}}", v)
	}
	return out
}

func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}

// Interpolate substitutes {{param}} placeholders in a template string with
// params (the same vocabulary the module service commands use).
func Interpolate(tpl string, params map[string]string) string {
	return interpolate(tpl, params)
}

// config.RemoteEnvLookup cannot import module (cycle), so the module
// package installs the lookup at init: module id -> [remote] declaration
// with the workspace discovery precedence applied.
func init() {
	config.RemoteEnvLookup = func(wsRoot string) map[string]config.ModuleRemote {
		defs, err := Discover(wsRoot)
		if err != nil {
			return nil
		}
		out := make(map[string]config.ModuleRemote, len(defs))
		for id, def := range defs {
			if def.Remote == nil {
				continue
			}
			out[id] = config.ModuleRemote{Port: def.Remote.Port, Env: def.Remote.Env}
		}
		return out
	}
}
