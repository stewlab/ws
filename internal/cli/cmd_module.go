package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	goruntime "runtime"
	"ws/internal/config"
	"ws/internal/module"
	"ws/internal/runtime"
	"ws/internal/services"
)

func newModuleCommand(wsRoot string) *cobra.Command {
	modCmd := &cobra.Command{
		Use:     "module",
		Aliases: []string{"modules", "mod"},
		Short:   "Discover, inspect, enable, and manage container modules",
	}

	var flagJSON bool
	var flagFormat string
	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List container modules and their live and configured status",
		RunE: func(cmd *cobra.Command, args []string) error {
			mods, err := module.List(wsRoot)
			if err != nil {
				return err
			}
			cfg, _ := config.Load(flagConfigPath, wsRoot)
			activeMods := make(map[string]config.ModuleConfig)
			defaultExp := "localhost"
			if cfg != nil {
				activeMods = cfg.Modules
				if cfg.Security.DefaultExposure != "" {
					defaultExp = cfg.Security.DefaultExposure
				}
			}

			resolvedSvcs, _ := resolveWorkspaceServices(wsRoot)
			svcByName := make(map[string]ResolvedService, len(resolvedSvcs))
			for _, s := range resolvedSvcs {
				svcByName[s.Name] = s
			}

			prof, host, rErr := resolveContext(wsRoot, nil)
			containerRunning := false
			cName := ""
			if rErr == nil && host != nil && prof != nil {
				cName = prof.ContainerName
				if st, sErr := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, cName); sErr == nil {
					containerRunning = st.Running
				}
			}

			if flagJSON || flagFormat == "json" {
				data, _ := json.MarshalIndent(map[string]any{
					"workspace":  wsRoot,
					"modules":    mods,
					"configured": activeMods,
					"services":   resolvedSvcs,
				}, "", "  ")
				fmt.Println(string(data))
				return nil
			}

			headerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
			goodStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#04B575"))
			dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
			keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF"))

			title := "Container Modules:"
			if cName != "" {
				title = fmt.Sprintf("Container Modules (%s):", cName)
			}
			fmt.Println(headerStyle.Render(title))
			fmt.Printf("  %-12s  %-16s  %-28s  %-12s  %s\n", "STATUS", "MODULE", "ACCESS URL", "SOURCE", "DESCRIPTION")

			seen := make(map[string]bool)
			printRow := func(name, statusStr, accessURL, source, desc string) {
				if accessURL == "" {
					accessURL = "-"
				}
				pad := 14 - lipgloss.Width(statusStr)
				if pad < 2 {
					pad = 2
				}
				namePad := 18 - len(name)
				if namePad < 2 {
					namePad = 2
				}
				srcPad := 14 - len(source)
				if srcPad < 2 {
					srcPad = 2
				}
				fmt.Printf("  %s%s%s%s%-28s  %s%s%s\n",
					statusStr, strings.Repeat(" ", pad),
					keyStyle.Render(name), strings.Repeat(" ", namePad),
					accessURL,
					dimStyle.Render(source), strings.Repeat(" ", srcPad),
					desc)
			}

			// First display all resolved workspace modules (in the exact order of `ws status`)
			modByName := make(map[string]module.Definition, len(mods))
			for _, m := range mods {
				modByName[m.Name] = m
			}
			for _, svc := range resolvedSvcs {
				seen[svc.Name] = true
				running := false
				if containerRunning && host != nil && cName != "" {
					running = isServiceRunning(host, cName, svc)
				}
				statusStr := dimStyle.Render("○ stopped")
				if running {
					statusStr = goodStyle.Render("● running")
				} else if !svc.Enabled {
					statusStr = dimStyle.Render("◌ disabled")
				}
				accessURL := svc.AccessURL
				if accessURL == "" {
					accessURL = svc.CalcAccessURL()
				}
				source := "workspace"
				if m, ok := modByName[svc.Name]; ok && m.Source != "" {
					source = m.Source
				}
				printRow(svc.Name, statusStr, accessURL, source, svc.CleanDesc())
			}

			// Then display any remaining catalog modules not yet in resolvedSvcs
			for _, m := range mods {
				if seen[m.Name] {
					continue
				}
				statusStr := dimStyle.Render("◌ disabled")
				exposureStr := m.DefaultExposure
				if defaultExp != "" {
					exposureStr = defaultExp
				}
				portStr := m.DefaultPort
				if mc, ok := activeMods[m.Name]; ok {
					if mc.Enabled == nil || *mc.Enabled {
						statusStr = dimStyle.Render("○ stopped")
					}
					if mc.Port != "" {
						portStr = mc.Port
					}
					if mc.Exposure != "" {
						exposureStr = mc.Exposure
					}
				}
				proto := "http"
				accessTmpl := ""
				if sc, ok := m.Services[m.Name]; ok {
					if sc.Protocol != "" {
						proto = sc.Protocol
					}
					if sc.AccessURL != "" {
						accessTmpl = sc.AccessURL
					}
				}
				accessURL := (services.ResolvedService{
					Name:      m.Name,
					Port:      portStr,
					Protocol:  proto,
					Exposure:  exposureStr,
					AccessURL: accessTmpl,
				}).CalcAccessURL()
				printRow(m.Name, statusStr, accessURL, m.Source, services.CleanDescription(m.Description))
			}
			wsToken := config.ReadWorkspaceToken(wsRoot)
			if wsToken != "" {
				fmt.Printf("\n  %s %s %s\n",
					headerStyle.Render("Access Token:"),
					wsToken,
					dimStyle.Render("(shared across HTTP modules via ?token=<tok> or browser login; 'ws token --rotate')"))
			}
			fmt.Println()
			return nil
		},
	}
	listCmd.Flags().BoolVarP(&flagJSON, "json", "j", false, "Output as JSON")
	listCmd.Flags().StringVar(&flagFormat, "format", "", "Output format (json)")

	var flagInfoJSON bool
	var flagInfoFormat string
	infoCmd := &cobra.Command{
		Use:   "info <name>",
		Short: "Show detailed configuration schema and services for a module",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defs, err := module.Discover(wsRoot)
			if err != nil {
				return err
			}
			m, ok := defs[args[0]]
			if !ok {
				return fmt.Errorf("module %q not found", args[0])
			}
			if flagInfoJSON || flagInfoFormat == "json" {
				data, err := json.MarshalIndent(m, "", "  ")
				if err != nil {
					return err
				}
				fmt.Println(string(data))
				return nil
			}
			keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
			valStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF"))

			fmt.Printf("%s         %s (%s)\n", keyStyle.Render("Module:"), valStyle.Render(m.Name), m.Source)
			fmt.Printf("%s    %s\n", keyStyle.Render("Description:"), valStyle.Render(m.Description))
			fmt.Printf("%s   :%s\n", keyStyle.Render("Default Port:"), valStyle.Render(m.DefaultPort))
			fmt.Printf("%s       %s\n", keyStyle.Render("Exposure:"), valStyle.Render(m.DefaultExposure))
			if len(m.Packages) > 0 {
				fmt.Printf("%s       %s\n", keyStyle.Render("Packages:"), valStyle.Render(strings.Join(m.Packages, ", ")))
			}
			if len(m.DataPaths) > 0 {
				fmt.Printf("%s     %s\n", keyStyle.Render("Data Paths:"), valStyle.Render(strings.Join(m.DataPaths, ", ")))
			}
			if len(m.Services) > 0 {
				fmt.Printf("\n%s\n", keyStyle.Render("Declared Services:"))
				for sName, sc := range m.Services {
					portInfo := ""
					p := sc.Port
					if p == "{{port}}" {
						p = m.DefaultPort
					}
					if p != "" {
						portInfo = fmt.Sprintf(" (port :%s)", strings.TrimPrefix(p, ":"))
					}
					fmt.Printf("  • %s: %s%s\n", sName, sc.Description, portInfo)
				}
			}
			return nil
		},
	}
	infoCmd.Flags().BoolVarP(&flagInfoJSON, "json", "j", false, "Output info as JSON")
	infoCmd.Flags().StringVar(&flagInfoFormat, "format", "", "Output format (json)")

	var flagEnablePort string
	var flagEnableExposure string
	enableCmd := &cobra.Command{
		Use:   "enable <name>",
		Short: "Enable a module in .ws/config.toml",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			defs, err := module.Discover(wsRoot)
			if err != nil {
				return err
			}
			def, ok := defs[name]
			if !ok {
				return fmt.Errorf("module %q not found (run 'ws module list')", name)
			}
			// Platform and capability gates: a module that cannot run here
			// or needs an absent host feature fails with one actionable
			// error instead of a broken service later.
			if len(def.Platforms) > 0 {
				supported := false
				for _, p := range def.Platforms {
					if p == goruntime.GOOS {
						supported = true
					}
				}
				if !supported {
					return fmt.Errorf("module %q supports platforms %s (running on %s)", name, strings.Join(def.Platforms, ", "), goruntime.GOOS)
				}
			}
			if len(def.RequiresFeatures) > 0 {
				_, host, hErr := resolveContext(wsRoot, nil)
				if hErr == nil && host != nil {
					for _, feature := range def.RequiresFeatures {
						if !hostFeatureSupported(host, feature) {
							return fmt.Errorf("module %q requires feature %q which this host/runtime does not provide", name, feature)
						}
					}
				}
			}
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				cfg = config.DefaultConfig()
			}
			if cfg.Modules == nil {
				cfg.Modules = make(map[string]config.ModuleConfig)
			}
			mc := cfg.Modules[name]
			t := true
			mc.Enabled = &t
			if flagEnablePort != "" {
				mc.Port = flagEnablePort
			}
			if flagEnableExposure != "" {
				mc.Exposure = flagEnableExposure
			}
			cfg.Modules[name] = mc

			savePath := cfg.LoadedPath
			if savePath == "" {
				savePath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			if err := cfg.Save(savePath); err != nil {
				return err
			}
			fmt.Printf("[ws] ✓ Enabled module %q in %s\n", name, savePath)
			return nil
		},
	}
	enableCmd.Flags().StringVar(&flagEnablePort, "port", "", "Port override")
	enableCmd.Flags().StringVar(&flagEnableExposure, "exposure", "", "Exposure override (localhost or lan)")

	disableCmd := &cobra.Command{
		Use:   "disable <name>",
		Short: "Disable a module in .ws/config.toml",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			if cfg.Modules == nil {
				cfg.Modules = make(map[string]config.ModuleConfig)
			}
			mc := cfg.Modules[name]
			f := false
			mc.Enabled = &f
			cfg.Modules[name] = mc

			savePath := cfg.LoadedPath
			if savePath == "" {
				savePath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			if err := cfg.Save(savePath); err != nil {
				return err
			}
			if prof, host, rErr := resolveContext(wsRoot, nil); rErr == nil && host != nil && prof != nil {
				svcs, _ := resolveWorkspaceServices(wsRoot)
				for _, s := range svcs {
					if s.Name == name {
						_ = stopSingleService(host, prof.ContainerName, s)
					}
				}
			}
			fmt.Printf("[ws] ✓ Disabled module %q in %s\n", name, savePath)
			return nil
		},
	}

	// Attach runtime module lifecycle commands (status, start, stop, restart, logs, check)
	svcCmd := newServiceCommand(wsRoot)
	for _, sub := range svcCmd.Commands() {
		switch sub.Name() {
		case "list":
			// Expose as `ws module status` since `ws module list` shows the catalog of available modules
			statusSub := *sub
			statusSub.Use = "status"
			statusSub.Aliases = nil
			statusSub.Short = "Show live running status of configured container modules"
			modCmd.AddCommand(&statusSub)
		case "start":
			subCopy := *sub
			subCopy.Use = "start [name...]"
			subCopy.Short = "Start registered module(s) inside the workspace container"
			modCmd.AddCommand(&subCopy)
		case "stop":
			subCopy := *sub
			subCopy.Use = "stop [name...]"
			subCopy.Short = "Stop running module(s) inside the workspace container"
			modCmd.AddCommand(&subCopy)
		case "restart":
			subCopy := *sub
			subCopy.Use = "restart [name...]"
			subCopy.Short = "Restart registered module(s) inside the workspace container"
			modCmd.AddCommand(&subCopy)
		case "logs":
			subCopy := *sub
			subCopy.Use = "logs <name>"
			subCopy.Short = "View or follow logs for a container module"
			modCmd.AddCommand(&subCopy)
		case "check":
			subCopy := *sub
			subCopy.Use = "check [name...]"
			subCopy.Short = "Run live health probes (HTTP, SSH banner, TCP socket) against workspace modules"
			modCmd.AddCommand(&subCopy)
		}
	}

	modCmd.AddCommand(listCmd, infoCmd, enableCmd, disableCmd)
	return modCmd
}

// hostFeatureSupported maps module feature requirements to detected host
// capabilities. Unknown feature names fail closed (typo protection).
func hostFeatureSupported(host *runtime.HostInfo, feature string) bool {
	switch feature {
	case "kvm":
		return host.HasKVM
	case "fuse":
		return host.HasFuse
	case "tun":
		return host.HasTun
	case "gpu", "dri":
		return host.HasDRI
	case "nvidia_cdi":
		return host.HasNvidiaCDI
	case "audio":
		return host.HasAudioDev || host.HasPulseSocket || host.HasPipewireSocket
	case "pulseaudio":
		return host.HasPulseSocket
	case "pipewire":
		return host.HasPipewireSocket
	case "wayland":
		return host.HasWayland
	default:
		return false
	}
}
