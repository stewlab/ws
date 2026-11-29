package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/module"
	"ws/internal/osinfo"
	"ws/internal/runtime"
	"ws/internal/runtimemod"
	"ws/internal/ui"
)

// doctorCheck is one preflight result.
type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // pass | warn | fail
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

// newDoctorCommand builds `ws doctor`: a read-only preflight of the whole
// workspace (config, runtime module, connection, bind visibility, OS
// definition, enabled modules). Exit 1 on any FAIL; --json for tooling.
// It aggregates the resolution machinery from W2-W5; it adds no probing
// logic of its own.
func newDoctorCommand(wsRoot string) *cobra.Command {
	var flagJSON bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Preflight the workspace: config, runtime module, connection, paths, OS, modules",
		RunE: func(cmd *cobra.Command, args []string) error {
			var checks []doctorCheck
			add := func(name, status, detail, hint string) {
				checks = append(checks, doctorCheck{Name: name, Status: status, Detail: detail, Hint: hint})
			}

			// 1. Config parses + validates; deprecated keys listed.
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				add("config", "fail", err.Error(), "fix the config errors above; `ws config migrate` rewrites deprecated keys")
				return reportDoctor(checks, flagJSON)
			}
			status := "pass"
			hint := ""
			if len(cfg.Deprecations) > 0 {
				status = "warn"
				hint = "`ws config migrate` rewrites deprecated keys"
			}
			add("config", status, fmt.Sprintf("%s (deprecated keys: %d)", cfg.LoadedPath, len(cfg.Deprecations)), hint)

			// 2. Runtime module resolution.
			prof, host, rErr := resolveContext(wsRoot, nil)
			if rErr != nil || host == nil {
				add("runtime", "fail", fmt.Sprintf("resolution failed: %v", rErr), "install a runtime module binary or pick one via `ws runtime list`")
				return reportDoctor(checks, flagJSON)
			}
			profName := "default"
			if prof != nil {
				profName = prof.Name
			}
			detail := fmt.Sprintf("%s (binary %s)", host.RuntimeName, host.RuntimeBin)
			hint = ""
			if host.RuntimeName != "spod" {
				if def, ok := runtimemod.Lookup(host.RuntimeName); ok {
					detail = fmt.Sprintf("%s module from %s (binary %s)", def.ID, def.Source, host.RuntimeBin)
					if trusted := firstSetEnv(def.Connection.Env); trusted != "" {
						detail += fmt.Sprintf("; connection via %s", trusted)
					}
				}
			} else {
				detail += " (embedded engine, Linux)"
			}
			if host.RuntimeName == "spod" && !runtime.NativeSpodSupported {
				add("runtime", "fail", detail, "the embedded engine is Linux-only; pick a runtime module (`ws runtime list`)")
			} else {
				add("runtime", "pass", detail, hint)
			}

			// 2b. spod starts containers by unsharing user, mount, PID, IPC
			// and UTS namespaces; Ubuntu 23.10+ AppArmor can deny exactly
			// that (docs/runtimes.md documents both remedies).
			if host.RuntimeName == "spod" && runtime.NativeSpodSupported {
				switch err := runtime.CheckSpodUserns(); {
				case err == nil:
					add("userns", "pass", "namespace creations for container starts are permitted", "")
				case errors.Is(err, runtime.ErrUsernsBlocked):
					add("userns", "fail", err.Error(), "docs/runtimes.md — the AppArmor profile or the sysctl named above fixes container start")
				default:
					add("userns", "warn", fmt.Sprintf("probe inconclusive: %v", err), "container start may still fail with the engine's own error")
				}
			}

			// 3. Workspace + home-volume bind visibility.
			runtime.ConfigureShareProbe(host)
			if prof != nil {
				if err := runtime.CheckBindVisible(wsRoot); err != nil {
					add("paths", "fail", err.Error(), "move the workspace under a shared root (docs/macos-setup.md)")
				} else {
					add("paths", "pass", fmt.Sprintf("workspace %s visible to %s", wsRoot, host.RuntimeName), "")
				}
			}

			// 4. OS definition + Containerfile.
			if prof != nil {
				if d, err := osinfo.Get(prof.OS); err != nil {
					add("os", "fail", err.Error(), "choose a discovered OS (`ws os list`) or author .ws/container/os/<id>/os.toml")
				} else {
					cf, _, ok := d.ContainerfileSources("", wsRoot)
					if !ok {
						add("os", "fail", fmt.Sprintf("OS %q resolves but no Containerfile was found", prof.OS), "author .ws/container/os/"+d.ID+"/Containerfile or run `ws os export`")
					} else {
						add("os", "pass", fmt.Sprintf("%s (%s, %s); Containerfile %d bytes", d.Name, d.ID, d.Source, len(cf)), "")
					}
				}
			}

			// 5. Enabled modules parse + features satisfiable.
			if prof != nil {
				defs, _ := module.Discover(wsRoot)
				enabled := 0
				failed := 0
				for name, mc := range cfg.Modules {
					if mc.Enabled != nil && !*mc.Enabled {
						continue
					}
					enabled++
					def, ok := defs[name]
					if !ok {
						add("modules", "fail", fmt.Sprintf("enabled module %q has no definition", name), "remove it from config or author .ws/modules/"+name+"/module.toml")
						failed++
						continue
					}
					for _, feature := range def.RequiresFeatures {
						if !hostFeatureSupported(host, feature) {
							add("modules", "fail", fmt.Sprintf("module %q requires feature %q", name, feature), "disable the module or provide the feature")
							failed++
						}
					}
				}
				if failed == 0 {
					add("modules", "pass", fmt.Sprintf("%d enabled modules OK (profile %s)", enabled, profName), "")
				}
			}

			return reportDoctor(checks, flagJSON)
		},
	}
	cmd.Flags().BoolVarP(&flagJSON, "json", "j", false, "Output as JSON")
	return cmd
}

func reportDoctor(checks []doctorCheck, asJSON bool) error {
	if asJSON {
		data, _ := json.MarshalIndent(checks, "", "  ")
		fmt.Println(string(data))
	} else {
		fmt.Println("ws doctor:")
		for _, c := range checks {
			// Only the marker is styled: ANSI codes inside a %-padded status
			// column would break the alignment.
			marker := ui.Ok.Render("✓")
			switch c.Status {
			case "warn":
				marker = ui.Warn.Render("!")
			case "fail":
				marker = ui.Err.Render("✗")
			}
			fmt.Printf("  %s %-9s %s\n", marker, c.Status, c.Name+": "+c.Detail)
			if c.Hint != "" {
				fmt.Printf("      hint: %s\n", ui.Hint.Render(c.Hint))
			}
		}
	}
	for _, c := range checks {
		if c.Status == "fail" {
			return fmt.Errorf("doctor found %d failure(s)", countFails(checks))
		}
	}
	return nil
}

func countFails(checks []doctorCheck) int {
	n := 0
	for _, c := range checks {
		if c.Status == "fail" {
			n++
		}
	}
	return n
}

func firstSetEnv(names []string) string {
	for _, n := range names {
		if os.Getenv(n) != "" {
			return n
		}
	}
	return ""
}
