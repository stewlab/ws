package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/template"
	"ws/internal/tui"
)

// newInitCommand builds `ws init`, the interactive setup wizard.
func newInitCommand(wsRoot string) *cobra.Command {
	var initFlags tui.WizardFlags
	var gpuFlag, audioFlag, kvmFlag, updateFlag, siteFlag bool
	var profileTemplate string

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Interactive setup wizard to configure container OS, GUI, and isolation",
		Long: `Interactive setup wizard to configure container OS, GUI, and isolation.

Every question can be answered with a flag; pass --yes to apply the flags
(along with the existing configuration and defaults) without any prompts.
Pass --template <name> (e.g. --template server) to initialize from a built-in profile template.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if initFlags.Dir == "" {
				if cwd, cwdErr := os.Getwd(); cwdErr == nil {
					initFlags.Dir = cwd
				}
			}
			if profileTemplate != "" {
				targetDir := config.ResolveFilePath(initFlags.Dir, wsRoot)
				wsDir := filepath.Join(targetDir, ".ws")
				cfgPath := filepath.Join(wsDir, "config.toml")

				// --yes must not imply --force: it only answers prompts, and
				// silently discarding an existing configuration is exactly
				// what --force exists to be asked for. Non-interactive runs
				// have no way to consent, so they refuse and name the flag.
				if _, statErr := os.Stat(cfgPath); statErr == nil && !initFlags.Force {
					if initFlags.Yes || !stdinIsTerminal() {
						return fmt.Errorf("%s already exists; pass --force (-f) to overwrite", cfgPath)
					}
					ok, pErr := promptYesNo(fmt.Sprintf("[ws] %s already exists. Overwrite with %q template? [y/N] ", cfgPath, profileTemplate))
					if pErr != nil {
						return pErr
					}
					if !ok {
						fmt.Println("[ws] Init cancelled — existing configuration kept.")
						return nil
					}
				}

				if err := os.MkdirAll(wsDir, 0755); err != nil {
					return fmt.Errorf("creating %s: %w", wsDir, err)
				}
				cfgBytes, err := template.Read(filepath.Join("profiles", profileTemplate, "config.toml"))
				if err != nil {
					return fmt.Errorf("unknown profile template %q: %w", profileTemplate, err)
				}
				if err := os.WriteFile(cfgPath, cfgBytes, 0644); err != nil {
					return err
				}
				hasLua := false
				if luaBytes, err := template.Read(filepath.Join("profiles", profileTemplate, "ws.lua")); err == nil {
					if err := os.WriteFile(filepath.Join(wsDir, "ws.lua"), luaBytes, 0644); err == nil {
						hasLua = true
					}
				}
				// Companion files (a package list the config's packages_file
				// points at, extra helpers) make a template self-contained:
				// copy everything the two files above do not already cover.
				var companions []string
				if names, err := template.Files(filepath.Join("profiles", profileTemplate)); err == nil {
					for _, name := range names {
						if name == "config.toml" || name == "ws.lua" {
							continue
						}
						data, rErr := template.Read(filepath.Join("profiles", profileTemplate, name))
						if rErr != nil {
							continue
						}
						if wErr := os.WriteFile(filepath.Join(wsDir, name), data, 0644); wErr == nil {
							companions = append(companions, name)
						}
					}
				}
				config.EnsureGitignore(wsDir)

				// Apply user-specified container name if provided via flag
				if initFlags.Name != "" {
					if cfg, cErr := config.Load(cfgPath, targetDir); cErr == nil {
						cfg.Defaults.ContainerName = initFlags.Name
						_ = cfg.Save(cfgPath)
					}
				}

				createdSitePath := ""
				if siteFlag {
					siteDir := filepath.Join(wsDir, "site")
					if err := os.MkdirAll(siteDir, 0755); err == nil {
						if siteBytes, err := template.Read("sites/index.html"); err == nil {
							siteDst := filepath.Join(siteDir, "index.html")
							if err := os.WriteFile(siteDst, siteBytes, 0644); err == nil {
								createdSitePath = siteDst
							}
						}
					}
				}

				cName := initFlags.Name
				if cName == "" {
					if loadedCfg, cErr := config.Load(cfgPath, targetDir); cErr == nil && loadedCfg.Defaults.ContainerName != "" {
						cName = loadedCfg.Defaults.ContainerName
					} else {
						cName = config.DefaultContainerName(targetDir)
					}
				}
				fmt.Printf("[ws] Initialized %q template (container: %s) in %s\n", profileTemplate, cName, wsDir)
				fmt.Printf("  • Created configuration:  %s\n", cfgPath)
				if hasLua {
					fmt.Printf("  • Created Lua extensions: %s\n", filepath.Join(wsDir, "ws.lua"))
				}
				for _, name := range companions {
					fmt.Printf("  • Created companion file: %s\n", filepath.Join(wsDir, name))
				}
				fmt.Printf("  • Created Git ignore:     %s\n", filepath.Join(wsDir, ".gitignore"))
				if createdSitePath != "" {
					fmt.Printf("  • Created project site:   %s\n", createdSitePath)
				}

				// Only bootstrapped workspaces get a summary card — printing one
				// unconditionally claimed "configuration saved" for sessions
				// where no bootstrap ran (integration campaign finding M-7).
				bootstrapped := false
				if !initFlags.Yes && stdinIsTerminal() {
					cfg, cErr := config.Load(cfgPath, targetDir)
					if cErr == nil && cfg.Bootstrap != nil && len(cfg.Bootstrap.Prompts) > 0 {
						if err := runDeclarativeBootstrap(targetDir, cfg.Bootstrap); err != nil {
							return err
						}
						bootstrapped = true
					} else {
						eng := newLuaEngine(targetDir)
						defer eng.Close()
						if err := eng.LoadExtensions(); err != nil {
							return err
						}
						if eng.BootstrapFn != nil {
							if err := eng.RunBootstrap(); err != nil {
								return err
							}
							bootstrapped = true
						}
					}
				}
				if bootstrapped {
					printBootstrapSummaryCard(targetDir, filepath.Join(wsDir, "state.json"))
				}
				return nil
			}
			if cmd.Flags().Changed("gpu") {
				initFlags.GPU = &gpuFlag
			}
			if cmd.Flags().Changed("audio") {
				initFlags.Audio = &audioFlag
			}
			if cmd.Flags().Changed("kvm") {
				initFlags.KVM = &kvmFlag
			}
			if cmd.Flags().Changed("update") {
				initFlags.UpdateOnCreate = &updateFlag
			}
			if err := tui.RunWizard(wsRoot, initFlags); err != nil {
				return err
			}
			if siteFlag {
				targetDir := config.ResolveFilePath(initFlags.Dir, wsRoot)
				siteDir := filepath.Join(targetDir, ".ws", "site")
				if err := os.MkdirAll(siteDir, 0755); err == nil {
					if siteBytes, err := template.Read("sites/index.html"); err == nil {
						siteDst := filepath.Join(siteDir, "index.html")
						if err := os.WriteFile(siteDst, siteBytes, 0644); err == nil {
							fmt.Printf("[ws] Created project website at %s\n", siteDst)
						}
					}
				}
			}
			return nil
		},
	}
	initCmd.Flags().StringVar(&profileTemplate, "template", "", "Initialize from a built-in profile template (e.g. 'server')")
	initCmd.Flags().BoolVar(&siteFlag, "site", false, "Generate zero-touch dynamic project website (.ws/site/index.html)")
	initCmd.Flags().StringVar(&initFlags.Dir, "dir", "", "Workspace directory that receives .ws/config.toml (default: current directory)")
	initCmd.Flags().StringVar(&initFlags.Config, "config", "", "Load the pre-seed configuration from this file instead of the target directory")
	initCmd.Flags().StringVar(&initFlags.Name, "name", "", "Container name (default: ws-<directory name>)")
	initCmd.Flags().StringVar(&initFlags.OS, "os", "", "Base OS: arch, ubuntu, fedora, alpine, freebsd")
	initCmd.Flags().StringVar(&initFlags.Runtime, "runtime", "", "Runtime module id (auto, spod, or one from `ws runtime list`)")
	initCmd.Flags().StringVar(&initFlags.Gui, "gui", "", "GUI mode: sway, labwc, cage, direct, none")
	initCmd.Flags().StringVar(&initFlags.Arch, "arch", "", "Target architecture: native, x86_64/amd64, aarch64/arm64, riscv64 (spod is always native)")
	initCmd.Flags().StringVar(&initFlags.Home, "home", "", "Home isolation: isolated, host, none")
	initCmd.Flags().StringVar(&initFlags.Network, "network", "", "Networking: host, private (spod requires host)")
	initCmd.Flags().StringVar(&initFlags.NestedContainers, "nested-containers", "", "Nested container mode: nested, shared, off")
	initCmd.Flags().StringVar(&initFlags.NestedContainers, "podman", "", "Deprecated alias for --nested-containers")
	_ = initCmd.Flags().MarkHidden("podman")
	initCmd.Flags().BoolVar(&gpuFlag, "gpu", false, "Pass through graphics devices")
	initCmd.Flags().BoolVar(&audioFlag, "audio", false, "Pass through audio devices and sockets")
	initCmd.Flags().BoolVar(&kvmFlag, "kvm", false, "Pass through /dev/kvm")
	initCmd.Flags().BoolVarP(&updateFlag, "update", "u", false, "Update container OS and software packages on first create")
	initCmd.Flags().BoolVar(&initFlags.Templates, "templates", false, "Export embedded Containerfiles and scripts to disk")
	initCmd.Flags().StringVar(&initFlags.TemplateDir, "template-dir", ".ws/container", "Destination for exported templates")
	initCmd.Flags().BoolVarP(&initFlags.Yes, "yes", "y", false, "Non-interactive: apply flags, configuration, and defaults without prompts")
	initCmd.Flags().BoolVarP(&initFlags.Force, "force", "f", false, "Overwrite existing .ws/config.toml without confirmation")
	return initCmd
}
