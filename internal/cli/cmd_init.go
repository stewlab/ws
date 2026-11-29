package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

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
				// The flag answers are the user's choices: apply them to the
				// template text directly — a load+save round-trip would
				// reformat the file and strip its comments.
				cfgBytes = applyTOMLSets(cfgBytes, templateOverrides(initFlags, cmd))
				// A fresh template config defaults to the runtime's network
				// mode, mirroring the wizard; the template text itself stays
				// runtime-neutral.
				if initFlags.Network == "" {
					if _, ok := tomlTableValue(cfgBytes, "defaults", "network_mode"); !ok {
						runtimeChoice := initFlags.Runtime
						if runtimeChoice == "" {
							runtimeChoice, _ = tomlTableValue(cfgBytes, "defaults", "runtime")
						}
						cfgBytes = applyTOMLSets(cfgBytes, map[string]map[string]any{
							"defaults": {"network_mode": tui.DefaultNetworkMode(runtimeChoice)},
						})
					}
				}
				if err := os.WriteFile(cfgPath, cfgBytes, 0644); err != nil {
					return err
				}
				// The written config must load and validate: a bad flag
				// value or a broken template fails here, not at the next
				// `ws run`.
				if _, err := config.Load(cfgPath, targetDir); err != nil {
					return fmt.Errorf("the generated configuration is invalid: %w", err)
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

// templateOverrides collects the flags set for `ws init --template` as TOML
// assignments per table. Only explicitly set flags appear; the template's
// own values win for everything else.
func templateOverrides(f tui.WizardFlags, cmd *cobra.Command) map[string]map[string]any {
	sets := map[string]map[string]any{}
	add := func(table, key string, value any) {
		if sets[table] == nil {
			sets[table] = map[string]any{}
		}
		sets[table][key] = value
	}
	for _, s := range []struct{ key, value string }{
		{"container_name", f.Name},
		{"os", f.OS},
		{"runtime", f.Runtime},
		{"gui_mode", f.Gui},
		{"arch", f.Arch},
		{"home_mode", f.Home},
		{"network_mode", f.Network},
		{"nested_container_mode", f.NestedContainers},
	} {
		if s.value != "" {
			add("defaults", s.key, s.value)
		}
	}
	for _, s := range []struct{ table, key, flag string }{
		{"hardware", "gpu", "gpu"},
		{"hardware", "audio", "audio"},
		{"hardware", "kvm", "kvm"},
		{"defaults", "update_on_create", "update"},
	} {
		if cmd.Flags().Changed(s.flag) {
			value, _ := cmd.Flags().GetBool(s.flag)
			add(s.table, s.key, value)
		}
	}
	return sets
}

// applyTOMLSets edits a TOML document textually: each listed key is set in
// its table, replacing an existing assignment line (its indentation and
// trailing comment survive) or inserting one right after the table header.
// Comments elsewhere and the key order are untouched, so a template stays a
// reviewable starting document instead of a reformatted dump.
//
// The editor understands the plain assignments these templates use — quoted
// strings, bare booleans, and trailing comments; a '#' inside a quoted
// value would be mistaken for a comment.
func applyTOMLSets(data []byte, tables map[string]map[string]any) []byte {
	// Pass 1: replace the assignments that exist.
	lines := strings.Split(string(data), "\n")
	section := ""
	replaced := map[string]bool{}
	for i, line := range lines {
		if header := tomlSection(line); header != "" {
			section = header
			continue
		}
		for key, value := range tables[section] {
			if replaced[section+"\x00"+key] {
				continue
			}
			if newline, ok := replaceAssignment(line, key, value); ok {
				lines[i] = newline
				replaced[section+"\x00"+key] = true
			}
		}
	}
	// Pass 2: insert the keys a table lacks right after its header, and
	// append tables the document does not have at all.
	var out []string
	present := map[string]bool{}
	for _, line := range lines {
		if header := tomlSection(line); header != "" {
			present[header] = true
			out = append(out, line)
			for _, key := range slices.Sorted(maps.Keys(tables[header])) {
				if !replaced[header+"\x00"+key] {
					out = append(out, formatAssignment(key, tables[header][key]))
				}
			}
			continue
		}
		out = append(out, line)
	}
	var missing []string
	for _, table := range slices.Sorted(maps.Keys(tables)) {
		if present[table] {
			continue
		}
		missing = append(missing, "["+table+"]")
		for _, key := range slices.Sorted(maps.Keys(tables[table])) {
			missing = append(missing, formatAssignment(key, tables[table][key]))
		}
	}
	if len(missing) > 0 {
		out = append(out, missing...)
	}
	return []byte(strings.Join(out, "\n"))
}

// tomlSection returns the table name of a header line, or "" for anything
// else. Array-of-table entries (e.g. [[mounts]]) are reported with their
// doubled brackets stripped, which keeps them distinct from the plain
// tables this editor targets only by exact name.
func tomlSection(line string) string {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[") || !strings.HasSuffix(trimmed, "]") {
		return ""
	}
	return strings.Trim(trimmed, "[]")
}

// replaceAssignment rewrites one key's value, keeping everything around it.
func replaceAssignment(line, key string, value any) (string, bool) {
	re := regexp.MustCompile(`^(\s*` + key + `\s*=\s*)(.*?)(\s*)(#.*)?$`)
	m := re.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	return m[1] + formatTOMLValue(value) + m[3] + m[4], true
}

// tomlTableValue returns a table's key as a string, unquoting quoted values.
func tomlTableValue(data []byte, table, key string) (string, bool) {
	section := ""
	for _, line := range strings.Split(string(data), "\n") {
		if header := tomlSection(line); header != "" {
			section = header
			continue
		}
		if section != table {
			continue
		}
		re := regexp.MustCompile(`^\s*` + key + `\s*=\s*(.*?)\s*(#.*)?$`)
		m := re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		return strings.Trim(m[1], `"`), true
	}
	return "", false
}

// formatAssignment renders a new key = value line.
func formatAssignment(key string, value any) string {
	return key + " = " + formatTOMLValue(value)
}

// formatTOMLValue renders a Go value as a TOML literal: strings quoted,
// booleans bare.
func formatTOMLValue(value any) string {
	switch v := value.(type) {
	case bool:
		return strconv.FormatBool(v)
	case string:
		return `"` + v + `"`
	default:
		return fmt.Sprint(v)
	}
}
