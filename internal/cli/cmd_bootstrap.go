package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"ws/internal/config"
)

func evalBootstrapWhen(when string, state map[string]any) bool {
	if when == "" {
		return true
	}
	parts := strings.SplitN(when, ":", 2)
	if len(parts) != 2 {
		return true
	}
	key, want := parts[0], parts[1]
	val, ok := state[key]
	if !ok {
		return false
	}
	switch v := val.(type) {
	case string:
		return v == want
	case []string:
		for _, item := range v {
			if item == want {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if fmt.Sprintf("%v", item) == want {
				return true
			}
		}
	}
	return false
}

func runDeclarativeBootstrap(wsRoot string, bc *config.BootstrapConfig) error {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#7D56F4"))
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))

	title := bc.Title
	if title == "" {
		title = "ws Workspace Bootstrap"
	}
	fmt.Println(titleStyle.Render(title))
	if bc.Description != "" {
		fmt.Println(dimStyle.Render(bc.Description))
	}

	state := loadStateMap(wsRoot)
	interactive := stdinIsTerminal() && os.Getenv("WS_NON_INTERACTIVE") != "1"

	for _, p := range bc.Prompts {
		if !evalBootstrapWhen(p.When, state) {
			continue
		}
		switch p.Type {
		case "multiselect":
			var opts []huh.Option[string]
			for _, o := range p.Options {
				label := o.Label
				if label == "" {
					label = o.Value
				}
				opts = append(opts, huh.NewOption(label, o.Value))
			}
			var choices []string
			if existing, ok := state[p.ID].([]any); ok {
				for _, item := range existing {
					choices = append(choices, fmt.Sprintf("%v", item))
				}
			} else if len(p.Defaults) > 0 {
				choices = append(choices, p.Defaults...)
			}
			if interactive {
				ms := huh.NewMultiSelect[string]().
					Title(p.Title).
					Description(p.Description).
					Options(opts...).
					Value(&choices)
				if err := huh.NewForm(huh.NewGroup(ms)).Run(); err != nil {
					return err
				}
			}
			state[p.ID] = choices

		case "select":
			var opts []huh.Option[string]
			for _, o := range p.Options {
				label := o.Label
				if label == "" {
					label = o.Value
				}
				opts = append(opts, huh.NewOption(label, o.Value))
			}
			choice := ""
			if existing, ok := state[p.ID].(string); ok && existing != "" {
				choice = existing
			} else if defStr, ok := p.Default.(string); ok {
				choice = defStr
			} else if len(opts) > 0 {
				choice = opts[0].Value
			}
			if interactive {
				sel := huh.NewSelect[string]().
					Title(p.Title).
					Description(p.Description).
					Options(opts...).
					Value(&choice)
				if err := huh.NewForm(huh.NewGroup(sel)).Run(); err != nil {
					return err
				}
			}
			state[p.ID] = choice

		case "input":
			val := ""
			if existing, ok := state[p.ID].(string); ok && existing != "" {
				val = existing
			} else if defStr, ok := p.Default.(string); ok {
				val = defStr
			}
			if interactive {
				inp := huh.NewInput().
					Title(p.Title).
					Description(p.Description).
					Value(&val)
				if err := huh.NewForm(huh.NewGroup(inp)).Run(); err != nil {
					return err
				}
			}
			state[p.ID] = val

		case "confirm":
			val := false
			if existing, ok := state[p.ID].(bool); ok {
				val = existing
			} else if defBool, ok := p.Default.(bool); ok {
				val = defBool
			}
			if interactive {
				conf := huh.NewConfirm().
					Title(p.Title).
					Description(p.Description).
					Value(&val)
				if err := huh.NewForm(huh.NewGroup(conf)).Run(); err != nil {
					return err
				}
			}
			state[p.ID] = val
		}
	}

	wsDir := filepath.Join(wsRoot, ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		return err
	}
	config.EnsureGitignore(wsDir)
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	statePath := filepath.Join(wsDir, "state.json")
	if err := os.WriteFile(statePath, data, 0644); err != nil {
		return err
	}

	printBootstrapSummaryCard(wsRoot, statePath)
	return nil
}

func printBootstrapSummaryCard(wsRoot, statePath string) {
	okStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#04B575"))
	secStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
	cmdStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFAF00"))

	fmt.Println()
	fmt.Println(okStyle.Render(fmt.Sprintf("✓ Bootstrap configuration saved to %s", statePath)))

	if cfg, err := config.Load("", wsRoot); err == nil {
		cName := cfg.Defaults.ContainerName
		if cName == "" {
			cName = config.DefaultContainerName(wsRoot)
		}
		labelStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
		fmt.Printf("  %s %s\n", labelStyle.Render("Container:"), cmdStyle.Render(cName))
	}

	services, _ := resolveWorkspaceServices(wsRoot)
	if len(services) > 0 {
		printServiceStatusTable(services, nil, filepath.Base(wsRoot), false)
	}

	fmt.Println(secStyle.Render("Next Steps:"))
	fmt.Printf("  1. Start container & modules (with OS update):   %s\n", cmdStyle.Render("ws run -u"))
	fmt.Printf("  2. Start in background (headless server mode):   %s\n", cmdStyle.Render("ws start -u"))
	fmt.Printf("  3. Check active module status anytime:           %s\n", cmdStyle.Render("ws module status"))
	fmt.Printf("  4. Re-run onboarding wizard anytime:             %s\n", cmdStyle.Render("ws bootstrap"))
	fmt.Println()
}

// newBootstrapCommand builds `ws bootstrap`.
func newBootstrapCommand(wsRoot string) *cobra.Command {
	var flagBootstrapYes bool
	bootstrapCmd := &cobra.Command{
		Use:   "bootstrap",
		Short: "Run the interactive workspace bootstrap wizard defined in .ws/config.toml or .ws/ws.lua",
		RunE: func(cmd *cobra.Command, args []string) error {
			// --yes takes the same consent-free path as WS_NON_INTERACTIVE=1:
			// prompts fall back to their defaults instead of asking.
			if flagBootstrapYes {
				os.Setenv("WS_NON_INTERACTIVE", "1")
			}
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err == nil && cfg.Bootstrap != nil && len(cfg.Bootstrap.Prompts) > 0 {
				return runDeclarativeBootstrap(wsRoot, cfg.Bootstrap)
			}
			eng := newLuaEngine(wsRoot)
			defer eng.Close()
			if err := eng.LoadExtensions(); err != nil {
				return err
			}
			if err := eng.RunBootstrap(); err != nil {
				return err
			}
			printBootstrapSummaryCard(wsRoot, filepath.Join(wsRoot, ".ws", "state.json"))
			return nil
		},
	}
	bootstrapCmd.Flags().BoolVarP(&flagBootstrapYes, "yes", "y", false,
		"Accept prompt defaults without asking (same as WS_NON_INTERACTIVE=1)")
	return bootstrapCmd
}
