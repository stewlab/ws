package security

import (
	"fmt"
	goRuntime "runtime"
	"strings"

	"ws/internal/config"
	"ws/internal/module"
	wsruntime "ws/internal/runtime"
	"ws/internal/runtimemod"
	"ws/internal/services"
)

// Severity indicates the risk level of an audit finding.
type Severity string

const (
	SeverityOK   Severity = "ok"
	SeverityInfo Severity = "info"
	SeverityWarn Severity = "warn"
	SeverityHigh Severity = "high"
)

// Finding represents a single security or data-integrity check result.
type Finding struct {
	ID          string   `json:"id"`
	Severity    Severity `json:"severity"`
	Category    string   `json:"category"` // "network", "sandbox", "data", "isolation"
	Summary     string   `json:"summary"`
	Remediation string   `json:"remediation,omitempty"`
}

// Report holds the complete security audit for a resolved workspace profile.
type Report struct {
	WorkspaceRoot   string    `json:"workspace_root"`
	Profile         string    `json:"profile"`
	Sandbox         string    `json:"sandbox"`
	DefaultExposure string    `json:"default_exposure"`
	NetworkMode     string    `json:"network_mode"`
	Runtime         string    `json:"runtime"`
	IsolationType   string    `json:"isolation_type"` // "linux-namespaces", "macos-vm", "microvm-krun"
	Findings        []Finding `json:"findings"`
	Passed          bool      `json:"passed"`
}

// Audit evaluates the resolved profile, services, and backup coverage for a workspace.
func Audit(wsRoot, profileName, configPath string) (*Report, error) {
	cfg, err := config.Load(configPath, wsRoot)
	if err != nil {
		return &Report{
			WorkspaceRoot: wsRoot,
			Profile:       profileName,
			Passed:        false,
			Findings: []Finding{
				{
					ID:          "config.invalid",
					Severity:    SeverityHigh,
					Category:    "sandbox",
					Summary:     fmt.Sprintf("Configuration error: %v", err),
					Remediation: "Fix invalid syntax or options in .ws/config.toml",
				},
			},
		}, nil
	}
	_ = module.ApplyToConfig(wsRoot, cfg)

	if profileName == "" {
		profileName = cfg.DefaultProfile
	}
	prof, err := cfg.Resolve(profileName)
	if err != nil {
		return &Report{
			WorkspaceRoot: wsRoot,
			Profile:       profileName,
			Passed:        false,
			Findings: []Finding{
				{
					ID:          "profile.unresolved",
					Severity:    SeverityHigh,
					Category:    "sandbox",
					Summary:     fmt.Sprintf("Profile %q cannot be resolved: %v", profileName, err),
					Remediation: "Verify profile exists in [profiles] or check default_profile",
				},
			},
		}, nil
	}

	svcs, _ := services.ResolveWorkspaceServices(wsRoot, prof.Name, configPath)
	host, hostErr := wsruntime.DetectHost(wsruntime.Preference(prof.Runtime, prof.RuntimeBin))

	rtName := prof.Runtime
	if host != nil && host.RuntimeName != "" {
		rtName = host.RuntimeName
	}

	isoType := "linux-namespaces (shared host kernel)"
	if prof.Sandbox == "microvm" {
		if host != nil && hostCaps(host).Bool("microvm") && (host.HasKrun || host.KrunBin != "") {
			isoType = "microvm-krun (hardware VM kernel isolation)"
		} else {
			isoType = fmt.Sprintf("linux-namespaces (microvm unsupported by %s)", rtName)
		}
	} else if goRuntime.GOOS == "darwin" {
		isoType = "macos-hypervisor-vm (hardware VM kernel isolation via Linux guest)"
	}

	rep := &Report{
		WorkspaceRoot:   wsRoot,
		Profile:         prof.Name,
		Sandbox:         prof.Sandbox,
		DefaultExposure: prof.Exposure,
		NetworkMode:     prof.NetworkMode,
		Runtime:         rtName,
		IsolationType:   isoType,
		Passed:          true,
	}

	if host == nil || rtName == "" || rtName == "auto" || hostErr != nil {
		rep.Passed = false
		rep.Findings = append(rep.Findings, Finding{
			ID:          "runtime.unknown",
			Severity:    SeverityHigh,
			Category:    "isolation",
			Summary:     fmt.Sprintf("Container runtime %q could not be detected or verified", prof.Runtime),
			Remediation: "Install spod or a runtime module (`ws runtime list`), or specify a valid --runtime",
		})
	}

	// 1. Check Sandbox & Isolation boundary
	if prof.Sandbox == "strict" {
		if host == nil || !hostCaps(host).Bool("strict") {
			rep.Passed = false
			rep.Findings = append(rep.Findings, Finding{
				ID:          "sandbox.strict_unsupported",
				Severity:    SeverityHigh,
				Category:    "sandbox",
				Summary:     fmt.Sprintf("Strict container hardening requested but runtime %q does not support it (needs the strict capability)", rtName),
				Remediation: "Choose a runtime module with the strict capability (`ws runtime list`), or set sandbox = 'standard'",
			})
		} else {
			rep.Findings = append(rep.Findings, Finding{
				ID:       "sandbox.strict",
				Severity: SeverityOK,
				Category: "sandbox",
				Summary:  "Strict container hardening enabled (--cap-drop=ALL, no-new-privileges, read-only rootfs)",
			})
		}
	} else if prof.Sandbox == "microvm" {
		if host == nil || !hostCaps(host).Bool("microvm") || (!host.HasKrun && host.KrunBin == "") {
			rep.Passed = false
			rep.Findings = append(rep.Findings, Finding{
				ID:          "sandbox.microvm_unsupported",
				Severity:    SeverityHigh,
				Category:    "sandbox",
				Summary:     fmt.Sprintf("MicroVM hardware isolation requested but runtime %q cannot enforce it (needs the microvm capability and krun)", rtName),
				Remediation: "Install libkrun/krun and choose a runtime module with the microvm capability (`ws runtime list`), or set sandbox = 'standard'",
			})
		} else {
			rep.Findings = append(rep.Findings, Finding{
				ID:       "sandbox.microvm",
				Severity: SeverityOK,
				Category: "sandbox",
				Summary:  "Hardware-isolated MicroVM mode enabled (krun)",
			})
		}
	} else if prof.Sandbox == "permissive" {
		rep.Findings = append(rep.Findings, Finding{
			ID:          "sandbox.permissive",
			Severity:    SeverityWarn,
			Category:    "sandbox",
			Summary:     "Permissive sandbox mode enabled (relaxed capabilities / seccomp=unconfined)",
			Remediation: "Set sandbox = 'standard' or 'strict' in [security] unless debugging low-level syscalls",
		})
	} else {
		rep.Findings = append(rep.Findings, Finding{
			ID:       "sandbox.standard",
			Severity: SeverityOK,
			Category: "sandbox",
			Summary:  "Standard rootless user-namespace isolation enabled (--userns=keep-id)",
		})
	}

	if prof.HomeMode == "host" {
		rep.Passed = false
		rep.Findings = append(rep.Findings, Finding{
			ID:          "sandbox.host_home",
			Severity:    SeverityHigh,
			Category:    "sandbox",
			Summary:     "home_mode = 'host' mounts your entire host home directory (including ~/.ssh) into the container",
			Remediation: "Set home_mode = 'isolated' or 'none' in .ws/config.toml",
		})
	} else {
		rep.Findings = append(rep.Findings, Finding{
			ID:       "sandbox.isolated_home",
			Severity: SeverityOK,
			Category: "sandbox",
			Summary:  fmt.Sprintf("Home directory is %s (host ~/.ssh and credentials are not exposed)", prof.HomeMode),
		})
	}

	if prof.NestedContainerMode == "nested" {
		rep.Findings = append(rep.Findings, Finding{
			ID:          "sandbox.nested_seccomp",
			Severity:    SeverityWarn,
			Category:    "sandbox",
			Summary:     "nested_container_mode = 'nested' disables seccomp (seccomp=unconfined) inside this container",
			Remediation: "Set nested_container_mode = 'off' unless building nested containers inside this workspace",
		})
	}

	// 2. Check Module Exposure & Port Conflicts
	backupSources := make(map[string]bool)
	if cfg.Backup != nil {
		for _, src := range cfg.Backup.Sources {
			backupSources[src] = true
		}
	}
	hasBackupTasks := false
	for tName := range cfg.Tasks {
		if strings.HasPrefix(tName, "backup-") {
			hasBackupTasks = true
			break
		}
	}

	seenPorts := make(map[string]string)

	for _, svc := range svcs {
		if !svc.Enabled {
			continue
		}
		if svc.Port != "" {
			exp := svc.Exposure
			if exp == "" {
				exp = prof.Exposure
			}
			if exp == "lan" {
				rep.Findings = append(rep.Findings, Finding{
					ID:          "network.lan_exposed." + svc.Name,
					Severity:    SeverityInfo,
					Category:    "network",
					Summary:     fmt.Sprintf("Module %q (port :%s) is explicitly exposed to LAN (0.0.0.0)", svc.Name, svc.Port),
					Remediation: fmt.Sprintf("Run 'ws expose %s localhost' to restrict to 127.0.0.1 if LAN access is not needed", svc.Name),
				})
			} else {
				rep.Findings = append(rep.Findings, Finding{
					ID:       "network.localhost." + svc.Name,
					Severity: SeverityOK,
					Category: "network",
					Summary:  fmt.Sprintf("Module %q (port :%s) is restricted to localhost (127.0.0.1)", svc.Name, svc.Port),
				})
			}

			if prevSvc, exists := seenPorts[svc.Port]; exists {
				rep.Findings = append(rep.Findings, Finding{
					ID:          "network.port_conflict." + svc.Name,
					Severity:    SeverityWarn,
					Category:    "network",
					Summary:     fmt.Sprintf("Module %q and %q both configure port :%s", svc.Name, prevSvc, svc.Port),
					Remediation: fmt.Sprintf("Assign distinct ports to %q and %q in .ws/config.toml", svc.Name, prevSvc),
				})
			} else {
				seenPorts[svc.Port] = svc.Name
			}
		}

		// 3. Check Data & Backup coverage
		for _, dp := range svc.DataPaths {
			covered := backupSources[dp] || hasBackupTasks
			if !covered && len(backupSources) > 0 {
				rep.Findings = append(rep.Findings, Finding{
					ID:          "data.unbacked." + svc.Name,
					Severity:    SeverityWarn,
					Category:    "data",
					Summary:     fmt.Sprintf("Module %q data path %q is not listed in [backup].sources", svc.Name, dp),
					Remediation: fmt.Sprintf("Add %q to [backup].sources in .ws/config.toml", dp),
				})
			}
		}
	}

	return rep, nil
}

// hostCaps resolves the effective capability set for a detected host's
// runtime module (mirrors the runtime package's negotiation).
func hostCaps(host *wsruntime.HostInfo) runtimemod.CapabilitySet {
	if host == nil || host.RuntimeName == "spod" {
		return runtimemod.CapabilitySet{}
	}
	if host.Def != nil {
		return host.Def.Capabilities.Effective(goosName())
	}
	if def, ok := runtimemod.Lookup(host.RuntimeName); ok {
		return def.Capabilities.Effective(goosName())
	}
	return runtimemod.SyntheticDocker(host.RuntimeBin).Capabilities.Effective(goosName())
}

func goosName() string { return goRuntime.GOOS }
