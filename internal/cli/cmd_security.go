package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/module"
	"ws/internal/security"
)

func newSecurityCommand(wsRoot string) *cobra.Command {
	secCmd := &cobra.Command{
		Use:     "security",
		Aliases: []string{"sec"},
		Short:   "Audit workspace security posture, exposure, and isolation boundaries",
	}

	var flagJSON bool
	var flagFormat string
	auditCmd := &cobra.Command{
		Use:   "audit",
		Short: "Run security and data integrity audit on active profile and services",
		RunE: func(cmd *cobra.Command, args []string) error {
			rep, err := security.Audit(wsRoot, flagProfile, flagConfigPath)
			if err != nil {
				return err
			}

			if flagJSON || flagFormat == "json" {
				data, _ := json.MarshalIndent(rep, "", "  ")
				fmt.Println(string(data))
				return nil
			}

			headerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#7D56F4"))
			keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
			valStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF"))
			dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#767676"))

			okStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#04B575"))
			infoStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
			warnStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFAF00"))
			highStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FF5F87"))

			fmt.Println(headerStyle.Render("ws Security & Data Integrity Audit:"))
			fmt.Printf("  %s          %s\n", keyStyle.Render("Profile:"), valStyle.Render(rep.Profile))
			fmt.Printf("  %s          %s\n", keyStyle.Render("Sandbox:"), valStyle.Render(rep.Sandbox))
			fmt.Printf("  %s         %s\n", keyStyle.Render("Exposure:"), valStyle.Render(rep.DefaultExposure))
			fmt.Printf("  %s          %s\n", keyStyle.Render("Network:"), valStyle.Render(rep.NetworkMode))
			fmt.Printf("  %s        %s\n", keyStyle.Render("Isolation:"), dimStyle.Render(rep.IsolationType))
			fmt.Println()

			fmt.Printf("  %-8s  %-10s  %s\n", "LEVEL", "CATEGORY", "FINDING")
			for _, f := range rep.Findings {
				lvl := okStyle.Render("[OK]")
				switch f.Severity {
				case security.SeverityInfo:
					lvl = infoStyle.Render("[INFO]")
				case security.SeverityWarn:
					lvl = warnStyle.Render("[WARN]")
				case security.SeverityHigh:
					lvl = highStyle.Render("[HIGH]")
				}
				fmt.Printf("  %-17s  %-10s  %s\n", lvl, f.Category, f.Summary)
				if f.Remediation != "" {
					fmt.Printf("               %s %s\n", dimStyle.Render("↳ Fix:"), valStyle.Render(f.Remediation))
				}
			}
			fmt.Println()

			if rep.Passed {
				fmt.Println(okStyle.Render("✓ Overall security audit passed."))
			} else {
				fmt.Println(warnStyle.Render("⚠ Action required: high-risk findings detected (see Fix hints above)."))
			}
			return nil
		},
	}
	auditCmd.Flags().BoolVarP(&flagJSON, "json", "j", false, "Output audit results as JSON")
	auditCmd.Flags().StringVar(&flagFormat, "format", "", "Output format (json)")

	secCmd.AddCommand(auditCmd)
	return secCmd
}

func newExposeCommand(wsRoot string) *cobra.Command {
	exposeCmd := &cobra.Command{
		Use:   "expose <module|all> <localhost|lan>",
		Short: "Quickly set network exposure scope for a module or all modules (localhost or lan)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			moduleName := args[0]
			exposure := strings.ToLower(args[1])
			if exposure != "localhost" && exposure != "lan" {
				return fmt.Errorf("invalid exposure %q (must be 'localhost' or 'lan')", exposure)
			}

			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				cfg = config.DefaultConfig()
			}

			if moduleName == "all" || moduleName == "default" {
				cfg.Security.DefaultExposure = exposure
				for k, mc := range cfg.Modules {
					if mc.Exposure != "" {
						mc.Exposure = exposure
						cfg.Modules[k] = mc
					}
				}
				for k, sc := range cfg.Services {
					if sc.Exposure != "" {
						sc.Exposure = exposure
						cfg.Services[k] = sc
					}
				}
			} else {
				// Validate module exists in catalog or workspace services
				defs, _ := module.Discover(wsRoot)
				svcExists := false
				if cfg.Services != nil {
					_, svcExists = cfg.Services[moduleName]
				}
				if _, catExists := defs[moduleName]; !catExists && !svcExists {
					return fmt.Errorf("module %q not found (run 'ws module list')", moduleName)
				}

				updated := false
				// 1. Update in modules if present
				if cfg.Modules != nil {
					if mc, ok := cfg.Modules[moduleName]; ok {
						mc.Exposure = exposure
						cfg.Modules[moduleName] = mc
						updated = true
					}
				}

				// 2. Update in services
				if cfg.Services != nil {
					if sc, ok := cfg.Services[moduleName]; ok {
						sc.Exposure = exposure
						cfg.Services[moduleName] = sc
						updated = true
					}
				}

				// If not yet explicitly declared, declare it under modules
				// If not yet explicitly declared, refuse: silently enabling a
				// module as a side effect of an exposure change both surprises
				// the user and boots services they never asked for (found by
				// the integration campaign — reverting the exposure did not
				// revert the enablement).
				if !updated {
					return fmt.Errorf("module %q is not enabled — enable it first with 'ws module enable %s', then set its exposure", moduleName, moduleName)
				}
			}

			savePath := cfg.LoadedPath
			if savePath == "" {
				savePath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			if err := cfg.Save(savePath); err != nil {
				return err
			}

			if moduleName == "all" || moduleName == "default" {
				fmt.Printf("[ws] ✓ Set default_exposure to %q in %s\n", exposure, savePath)
			} else {
				fmt.Printf("[ws] ✓ Set exposure of module %q to %q in %s\n", moduleName, exposure, savePath)
			}
			if exposure == "lan" {
				fmt.Printf("[ws] Note: module(s) are now configured for the local network (0.0.0.0). Run 'ws module restart' to apply.\n")
			} else {
				fmt.Printf("[ws] Note: module(s) are now restricted to localhost (127.0.0.1). Run 'ws module restart' to apply.\n")
			}
			return nil
		},
	}
	return exposeCmd
}
