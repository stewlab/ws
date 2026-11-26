package cli

import (
	"encoding/json"
	"fmt"
	"os"
	goruntime "runtime"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/runtime"
)

// newStatusCommand builds `ws status`.
func newStatusCommand(wsRoot string) *cobra.Command {
	var flagStatusJson bool
	var flagStatusQuiet bool
	statusCmd := &cobra.Command{
		Use:   "status [profile]",
		Short: "Show runtime, image, and container state for a profile",
		RunE: func(cmd *cobra.Command, args []string) error {
			prof, host, err := resolveContext(wsRoot, args)
			if err != nil {
				return err
			}
			d, err := osinfo.Get(prof.OS)
			if err != nil {
				return err
			}
			imageTag := prof.ImageName

			st, err := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName)
			if err != nil {
				return err
			}

			// Drift: does the recorded creation fingerprint still match?
			configDrift := false
			if states, serr := config.LoadState(wsRoot); serr == nil {
				if prev, ok := states[prof.Name]; ok && prev.ContainerHash != "" {
					cfData, pkgsData, hasRecipe := d.ContainerfileSources(prof.Containerfile, wsRoot)
					recipe := ""
					if hasRecipe {
						recipe = config.RecipeHash(cfData, pkgsData)
					}
					configDrift = prev.ContainerHash != config.ContainerFingerprint(prof, host.RuntimeName, imageTag, recipe)
				}
			}

			volName := config.HomeVolumeName(prof.ContainerName)
			volMountpoint := ""
			if prof.HomeMode == "isolated" {
				volMountpoint = runtime.HomeVolumePath(host, prof)
			}

			services, _ := resolveWorkspaceServices(wsRoot, prof.Name)

			gpu := "none"
			if host.HasNvidiaCDI {
				gpu = "nvidia-cdi"
			} else if host.HasDRI {
				gpu = "dri"
			}
			audio := "off"
			if host.HasPulseSocket {
				audio = "pipewire/pulse"
			}

			if flagStatusQuiet {
				if st.Running {
					return nil
				}
				os.Exit(1)
			}

			containerHome := "/home/user"
			if host.Username != "" {
				containerHome = fmt.Sprintf("/home/%s", host.Username)
			}

			if flagStatusJson {
				data, err := json.MarshalIndent(map[string]any{
					"profile":       prof.Name,
					"os":            d.Name,
					"os_id":         prof.OS,
					"arch":          prof.Arch,
					"runtime":       host.RuntimeName,
					"runtime_bin":   host.RuntimeBin,
					"container":     prof.ContainerName,
					"image":         imageTag,
					"image_present": runtime.ImageExists(host.RuntimeBin, host.RuntimeName, imageTag),
					"status":        st.Status,
					"running":       st.Running,
					"exists":        st.Exists,
					"config_loaded": config.FindConfigFile(wsRoot) != "",
					"config_drift":  configDrift,
					"network_mode":  prof.NetworkMode,
					"ports":         prof.Ports,
					"host": map[string]any{
						"gpu":        host.HasDRI || host.HasNvidiaCDI,
						"gpu_type":   gpu,
						"audio":      host.HasPulseSocket,
						"audio_type": audio,
						"kvm":        host.HasKVM,
						"wayland":    host.HasWayland,
					},
					"home_mode":     prof.HomeMode,
					"home_volume":   volName,
					"home_mount":    containerHome,
					"volume_path":   volMountpoint,
					"workspace_dir": wsRoot,
					"services":      services,
				}, "", "  ")
				if err != nil {
					return err
				}
				fmt.Println(string(data))
				return nil
			}

			fi, _ := os.Stdout.Stat()
			isTTY := fi != nil && (fi.Mode()&os.ModeCharDevice) != 0

			netStr := prof.NetworkMode
			if netStr == "host" && len(prof.Ports) > 0 && goruntime.GOOS != "linux" {
				// Effective network, not the configured request: on
				// non-Linux hosts builder.go falls back to private
				// networking with these ports published, because "host"
				// would only reach the engine VM.
				netStr = "published"
			}
			if len(prof.Ports) > 0 {
				netStr += fmt.Sprintf(" (ports: %s)", strings.Join(prof.Ports, ", "))
			}

			if isTTY {
				keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#00D7D7")).Bold(true)
				valStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF"))
				goodStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Bold(true)
				warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
				dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#767676"))

				fmt.Printf("%s    %s\n", keyStyle.Render("Profile:"), valStyle.Render(prof.Name))
				fmt.Printf("%s    %s (%s)\n", keyStyle.Render("OS:"), valStyle.Render(d.Name), dimStyle.Render(prof.Arch))
				fmt.Printf("%s    %s (%s)\n", keyStyle.Render("Runtime:"), valStyle.Render(host.RuntimeName), dimStyle.Render(host.RuntimeBin))
				fmt.Printf("%s  %s\n", keyStyle.Render("Container:"), valStyle.Render(prof.ContainerName))

				if cfgFile := config.FindConfigFile(wsRoot); cfgFile != "" {
					fmt.Printf("%s    %s\n", keyStyle.Render("Config:"), valStyle.Render(cfgFile))
				} else {
					fmt.Printf("%s    %s\n", keyStyle.Render("Config:"), warnStyle.Render("defaults (no config.toml — run 'ws init')"))
				}

				imageStateStr := dimStyle.Render(missingImageHint())
				if runtime.ImageExists(host.RuntimeBin, host.RuntimeName, imageTag) {
					imageStateStr = goodStyle.Render("present")
				}
				fmt.Printf("%s      %s [%s]\n", keyStyle.Render("Image:"), valStyle.Render(imageTag), imageStateStr)

				if !st.Exists {
					fmt.Printf("%s      %s\n", keyStyle.Render("State:"), dimStyle.Render("not created"))
				} else if st.Running {
					fmt.Printf("%s      %s\n", keyStyle.Render("State:"), goodStyle.Render("running"))
				} else {
					fmt.Printf("%s      %s %s\n", keyStyle.Render("State:"), warnStyle.Render(st.Status), dimStyle.Render("(start with: ws run "+prof.Name+")"))
				}

				fmt.Printf("%s    %s\n", keyStyle.Render("Network:"), valStyle.Render(netStr))

				fmt.Printf("%s    %s\n", keyStyle.Render("Storage:"), valStyle.Render(prof.HomeMode))
				if prof.HomeMode == "isolated" {
					if volMountpoint != "" {
						fmt.Printf("               %s %s\n", dimStyle.Render("Volume:"), valStyle.Render(volName))
						fmt.Printf("               %s %s -> %s\n", dimStyle.Render("Host Path:"), dimStyle.Render(volMountpoint), valStyle.Render(containerHome))
					} else {
						fmt.Printf("               %s %s %s -> %s\n", dimStyle.Render("Volume:"), valStyle.Render(volName), dimStyle.Render("(creates on container start)"), valStyle.Render(containerHome))
					}
				} else if prof.HomeMode == "none" {
					fmt.Printf("               %s -> %s\n", dimStyle.Render("Ephemeral container storage (discarded on rebuild/recreate)"), valStyle.Render(containerHome))
				} else if prof.HomeMode == "host" {
					fmt.Printf("               %s %s -> %s\n", dimStyle.Render("Host Path:"), valStyle.Render(host.HomeDir), valStyle.Render(containerHome))
				}
				fmt.Printf("               %s %s -> /workspace\n", dimStyle.Render("Workspace:"), valStyle.Render(wsRoot))

				fmt.Printf("%s       %s=%s  %s=%s  %s=%t  %s=%t\n",
					keyStyle.Render("Host:"),
					dimStyle.Render("gpu"), valStyle.Render(gpu),
					dimStyle.Render("audio"), valStyle.Render(audio),
					dimStyle.Render("kvm"), host.HasKVM,
					dimStyle.Render("wayland"), host.HasWayland)

				if configDrift {
					fmt.Printf("%s     %s\n", keyStyle.Render("Drift:"), warnStyle.Render("config changed since creation (re-run with --recreate to apply)"))
				}

				if len(services) > 0 {
					printServiceStatusTable(services, host, prof.ContainerName, st.Running)
				}
				return nil
			}

			fmt.Printf("Profile:    %s\n", prof.Name)
			fmt.Printf("OS:         %s (%s)\n", d.Name, prof.Arch)
			fmt.Printf("Runtime:    %s (%s)\n", host.RuntimeName, host.RuntimeBin)
			fmt.Printf("Container:  %s\n", prof.ContainerName)

			if cfgFile := config.FindConfigFile(wsRoot); cfgFile != "" {
				fmt.Printf("Config:     %s\n", cfgFile)
			} else {
				fmt.Printf("Config:     defaults (no config.toml — run 'ws init')\n")
			}

			imageState := missingImageHint()
			if runtime.ImageExists(host.RuntimeBin, host.RuntimeName, imageTag) {
				imageState = "present"
			}
			fmt.Printf("Image:      %s [%s]\n", imageTag, imageState)

			if !st.Exists {
				fmt.Printf("State:      not created\n")
			} else if st.Running {
				fmt.Printf("State:      running\n")
			} else {
				fmt.Printf("State:      %s (start with: ws run %s)\n", st.Status, prof.Name)
			}

			fmt.Printf("Network:    %s\n", netStr)

			fmt.Printf("Storage:    %s\n", prof.HomeMode)
			if prof.HomeMode == "isolated" {
				if volMountpoint != "" {
					fmt.Printf("            Volume:    %s\n", volName)
					fmt.Printf("            Host Path: %s -> %s\n", volMountpoint, containerHome)
				} else {
					fmt.Printf("            Volume:    %s (creates on container start) -> %s\n", volName, containerHome)
				}
			} else if prof.HomeMode == "none" {
				fmt.Printf("            Ephemeral container storage (discarded on rebuild/recreate) -> %s\n", containerHome)
			} else if prof.HomeMode == "host" {
				fmt.Printf("            Host Path: %s -> %s\n", host.HomeDir, containerHome)
			}
			fmt.Printf("            Workspace: %s -> /workspace\n", wsRoot)

			fmt.Printf("Host:       gpu=%s audio=%s kvm=%t wayland=%t\n", gpu, audio, host.HasKVM, host.HasWayland)

			if configDrift {
				fmt.Printf("Drift:      config changed since creation (re-run with --recreate to apply)\n")
			}

			if len(services) > 0 {
				printServiceStatusTable(services, host, prof.ContainerName, st.Running)
			}
			return nil
		},
	}
	statusCmd.Flags().BoolVarP(&flagStatusJson, "json", "j", false, "Output status as JSON")
	statusCmd.Flags().BoolVarP(&flagStatusQuiet, "quiet", "q", false, "Quiet check; exits with code 0 if running, 1 otherwise")
	return statusCmd
}
