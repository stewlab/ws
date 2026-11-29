package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	goruntime "runtime"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/pelletier/go-toml/v2"
	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/qemu"
	"ws/internal/runtimemod"
	"ws/internal/template"
)

var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#7D56F4")).
			MarginBottom(1)

	successStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#04B575")).
			MarginTop(1)

	dimStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#626262"))
)

// WizardFlags carries every wizard answer as a flag so the full setup is
// scriptable. Nil pointers mean "not specified"; the interactive form is
// skipped entirely when Yes is set.
type WizardFlags struct {
	Dir              string
	Config           string
	Name             string
	OS               string
	Runtime          string
	Gui              string
	Arch             string
	Home             string
	Network          string
	NestedContainers string
	GPU              *bool
	Audio            *bool
	KVM              *bool
	UpdateOnCreate   *bool
	ProfileTemplate  string
	Templates        bool
	TemplateDir      string
	Yes              bool
	Force            bool
}

var (
	// runtimeChoices is computed at init from the discovered runtime
	// modules so the wizard always offers what this binary can drive.
	runtimeChoices                 = runtimeChoiceList()
	guiChoices                     = []string{"sway", "labwc", "cage", "direct", "none"}
	homeChoices                    = []string{"isolated", "host", "none"}
	networkChoices                 = []string{"host", "private"}
	nestedContainerChoices         = []string{"nested", "shared", "off"}
	distroChoices                  = []string{"arch", "ubuntu", "fedora", "alpine", "freebsd"}
	allowed                flagSet = map[string][]string{
		"runtime":           runtimeChoices,
		"arch":              []string{"x86_64", "amd64", "aarch64", "arm64", "riscv64", "native"},
		"gui":               guiChoices,
		"home":              homeChoices,
		"network":           networkChoices,
		"nested-containers": nestedContainerChoices,
		"os":                distroChoices,
	}
)

type flagSet map[string][]string

func (f flagSet) validate(field, value string) error {
	if value == "" {
		return nil
	}
	for _, choice := range f[field] {
		if value == choice {
			return nil
		}
	}
	return fmt.Errorf("invalid --%s value %q (want one of: %s)", field, value, strings.Join(f[field], ", "))
}

// effectiveRuntime resolves the auto runtime for the host platform: the
// embedded spod engine is the Linux driver.
func effectiveRuntime(choice string) string {
	if (choice == "" || choice == "auto") && runtime.GOOS == "linux" {
		return "spod"
	}
	if choice == "" {
		return "auto"
	}
	return choice
}

// expandDir makes a wizard directory answer absolute, expanding a leading ~.
func expandDir(path string) (string, error) {
	if path == "" {
		return "", errors.New("directory is required")
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		path = abs
	}
	return path, nil
}

// RunWizard configures the workspace container. With flags.Yes it applies the
// supplied flags (falling back to the loaded configuration and defaults)
// without any interaction; otherwise it shows the form, pre-seeded with the
// same precedence, and skips questions the selected runtime cannot use.
func RunWizard(workspaceRoot string, flags WizardFlags) error {
	for field, value := range map[string]string{
		"os": flags.OS, "runtime": flags.Runtime, "gui": flags.Gui,
		"arch": flags.Arch, "home": flags.Home, "network": flags.Network,
		"nested-containers": flags.NestedContainers,
	} {
		if err := allowed.validate(field, value); err != nil {
			return err
		}
	}

	targetDir := workspaceRoot
	if flags.Dir != "" {
		expanded, err := expandDir(flags.Dir)
		if err != nil {
			return err
		}
		targetDir = expanded
	}

	// Seed answers from the requested configuration, from an existing config
	// in the target directory, or from defaults, in that order.
	var cfg *config.Config
	var err error
	if flags.Config != "" {
		configPath, err := expandDir(flags.Config)
		if err != nil {
			return err
		}
		cfg, err = config.Load(configPath, "")
	} else {
		cfg, err = config.Load("", targetDir)
	}
	if err != nil {
		return fmt.Errorf("loading configuration: %w", err)
	}

	osChoice := first(flags.OS, cfg.Defaults.OS)
	runtimeChoice := first(flags.Runtime, cfg.Defaults.Runtime, "auto")
	guiChoice := first(flags.Gui, cfg.Defaults.GuiMode)
	archChoice := qemu.NormalizeArchKeepNative(first(flags.Arch, cfg.Defaults.Arch, "native"))
	homeChoice := first(flags.Home, cfg.Defaults.HomeMode, "isolated")
	// A saved config's network_mode is a choice the wizard wrote earlier;
	// only a fresh configuration gets the runtime-aware default.
	savedNetwork := ""
	if cfg.LoadedPath != "" {
		savedNetwork = cfg.Defaults.NetworkMode
	}
	networkChoice := seedNetworkChoice(flags.Network, savedNetwork, runtimeChoice)
	nestedChoice := first(flags.NestedContainers, cfg.Defaults.NestedContainerMode, "off")
	nameChoice := first(flags.Name, cfg.Defaults.ContainerName, config.DefaultContainerName(targetDir))
	gpuChoice := firstBool(flags.GPU, cfg.Hardware.GPU)
	audioChoice := firstBool(flags.Audio, cfg.Hardware.Audio)
	kvmChoice := firstBool(flags.KVM, cfg.Hardware.KVM)
	exportTemplates := flags.Templates
	templateExportPath := first(flags.TemplateDir, ".ws/container")
	defaultUpdate := false
	if cfg.Defaults.UpdateOnCreate != nil {
		defaultUpdate = *cfg.Defaults.UpdateOnCreate
	}
	updateChoice := firstBool(flags.UpdateOnCreate, defaultUpdate)
	defaultTemplate := "standard"
	if len(cfg.Services) > 0 || len(cfg.Modules) > 0 {
		defaultTemplate = "server"
	}
	templateChoice := first(flags.ProfileTemplate, defaultTemplate)

	saveChoice := true
	overwriteChoice := true
	hostArch := qemu.HostArch()
	if !flags.Yes && flags.Arch == "" && archChoice == hostArch {
		archChoice = "native"
	}

	if runtimeChoice != "" && !contains(runtimeChoices, runtimeChoice) {
		return fmt.Errorf("invalid runtime %q", runtimeChoice)
	}

	fmt.Println(titleStyle.Render("ws — Interactive Container Configuration"))
	fmt.Println(dimStyle.Render("Choose your preferred container OS, runtime engine, GUI mode, and isolation levels."))
	fmt.Println(dimStyle.Render("Press Esc or Ctrl+C at any prompt to cancel.\n"))

	if !flags.Yes {
		km := huh.NewDefaultKeyMap()
		km.Quit = key.NewBinding(
			key.WithKeys("ctrl+c", "esc"),
			key.WithHelp("esc", "cancel"),
		)

		// Phase 1: identity. The OS and runtime answers decide what phase 2
		// may offer, so they come first and are read before it is built.
		form1 := huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().
					Title("Workspace Template").
					Description("Choose a standard development workspace or a headless server appliance").
					Options(
						huh.NewOption("Standard Workspace (Interactive development environment, CLI & GUI)", "standard"),
						huh.NewOption("Server Appliance (Borg SSH vault, Ollama LLM, sccache, Forgejo, Registry)", "server"),
					).
					Value(&templateChoice),

				huh.NewInput().
					Title("Workspace Directory").
					Description("Where the .ws configuration directory is created").
					Value(&targetDir),

				huh.NewSelect[string]().
					Title("Container Operating System").
					Description("Choose the base operating system").
					Options(distroOptions()...).
					Value(&osChoice),

				huh.NewSelect[string]().
					Title("Container Runtime Engine").
					Description("Select runtime driver (auto uses embedded spod on Linux)").
					Options(runtimeSelectOptions()...).
					Value(&runtimeChoice),

				huh.NewInput().
					Title("Container Name").
					Description("Defaults to ws-<directory>; used when the container is created").
					Value(&nameChoice),
			),
		).WithKeyMap(km)

		if err := form1.Run(); err != nil {
			if errors.Is(err, huh.ErrUserAborted) {
				fmt.Println(dimStyle.Render("\nSetup cancelled. No changes were saved."))
				return nil
			}
			return err
		}

		// Answers seeded from an existing config may not fit the OS the
		// user just picked; fall back to a mode the image can run.
		osInfo, err := osinfo.Get(osChoice)
		if err != nil {
			return err
		}
		if !osInfo.SupportsGuiMode(guiChoice) {
			guiChoice = "none"
		}
		if archChoice != "native" && !contains(osInfo.SupportedArches, archChoice) {
			archChoice = "native"
		}
		effective := effectiveRuntime(runtimeChoice)

		// The runtime answer may have changed in phase 1; re-derive the
		// network preselection for it unless the user or a saved config
		// already chose one.
		networkChoice = seedNetworkChoice(flags.Network, savedNetwork, runtimeChoice)

		// Phase 2: everything that depends on the phase 1 answers. GUI
		// options are filtered to the OS's compositors, the architecture
		// options to the OS's ports, and nested containers appear only for
		// podman on an image that ships the mapping helpers.
		form2 := huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().
					Title("Desktop GUI Mode").
					Description("Only modes with a compositor in the image are offered").
					Options(guiOptions(osChoice)...).
					Value(&guiChoice),

				huh.NewSelect[string]().
					Title("Home Directory Isolation").
					Description("Controls how /home/<user> is persisted").
					Options(
						huh.NewOption("Isolated (Persistent named volume at /home/<user> — keeps host clean)", "isolated"),
						huh.NewOption("Host (Directly mount host $HOME — shared auth & configs)", "host"),
						huh.NewOption("None (Ephemeral container layer — discarded when stopped)", "none"),
					).
					Value(&homeChoice),
			),

			// Overwrite protection: the check is live, so editing the
			// directory above re-evaluates it before the user proceeds.
			huh.NewGroup(
				huh.NewConfirm().
					Title("An existing configuration was found in this directory").
					Description("Proceeding replaces .ws/config.toml with the answers below.").
					Affirmative("Overwrite").
					Negative("Keep existing").
					Value(&overwriteChoice),
			).WithHideFunc(func() bool {
				if flags.Force {
					return true
				}
				_, err := os.Stat(filepath.Join(targetDir, ".ws", "config.toml"))
				return err != nil
			}),

			huh.NewGroup(
				huh.NewConfirm().
					Title("Update Container OS & Software on First Create?").
					Description("Automatically upgrade all container OS and software packages when first created").
					Value(&updateChoice),
			),

			// spod pulls native-architecture images and uses host
			// networking; both questions only apply to external runtimes.
			huh.NewGroup(
				huh.NewSelect[string]().
					Title("Target Architecture").
					Description(fmt.Sprintf("Native runs natively (%s); others use rootless QEMU user-mode emulation", hostArch)).
					Options(archOptions(osInfo, hostArch)...).
					Value(&archChoice),

				huh.NewSelect[string]().
					Title("Networking").
					Description("Private networking requires an external runtime").
					Options(
						huh.NewOption("Private (Podman / Docker / Nerdctl; isolated with host-gateway)", "private"),
						huh.NewOption("Host (Required for spod; shares the host network)", "host"),
					).
					Value(&networkChoice),
			).WithHideFunc(func() bool { return effective == "spod" }),

			huh.NewGroup(
				huh.NewSelect[string]().
					Title("Nested Containers").
					Description("Container-in-container execution support").
					Options(
						huh.NewOption("Nested (Runs a separate in-container Podman engine)", "nested"),
						huh.NewOption("Shared (Mounts the host engine socket; configure the remote client)", "shared"),
						huh.NewOption("Off (No container engine plumbing)", "off"),
					).
					Value(&nestedChoice),
			).WithHideFunc(func() bool { return !moduleSupports(runtimeChoice, "nested_unmask") || !osInfo.SupportsNested }),

			huh.NewGroup(
				huh.NewConfirm().
					Title("GPU Acceleration").
					Description(gpuDescription(effective)).
					Value(&gpuChoice),

				huh.NewConfirm().
					Title("Audio Passthrough").
					Description("Pass through PipeWire / PulseAudio sockets and sound devices").
					Value(&audioChoice),

				huh.NewConfirm().
					Title("KVM Virtualization").
					Description("Pass through /dev/kvm for nested hypervisors & hardware acceleration").
					Value(&kvmChoice),
			),

			huh.NewGroup(
				huh.NewConfirm().
					Title("Eject / Copy Templates to Disk?").
					Description("Copy embedded Containerfiles and scripts to disk for manual editing").
					Value(&exportTemplates),

				huh.NewInput().
					Title("Template Destination Directory").
					Description("Where to copy the container templates").
					Value(&templateExportPath),
			),

			huh.NewGroup(
				huh.NewConfirm().
					Title("Save configuration?").
					Description("Save settings to .ws/config.toml (choose No to cancel)").
					Affirmative("Save").
					Negative("Cancel").
					Value(&saveChoice),
			),
		).WithKeyMap(km)

		if err := form2.Run(); err != nil {
			if errors.Is(err, huh.ErrUserAborted) {
				fmt.Println(dimStyle.Render("\nSetup cancelled. No changes were saved."))
				return nil
			}
			return err
		}
	}

	savePath := filepath.Join(targetDir, ".ws", "config.toml")
	if _, err := os.Stat(savePath); err == nil && !overwriteChoice && !flags.Yes && !flags.Force {
		fmt.Println(dimStyle.Render(fmt.Sprintf("\nSetup cancelled: %s already exists and overwrite was not confirmed.", savePath)))
		return nil
	}
	if !flags.Yes && !saveChoice {
		fmt.Println(dimStyle.Render("\nSetup cancelled without saving."))
		return nil
	}

	// spod constraints: concrete native architecture, host networking, no
	// podman plumbing.
	constrainToRuntime(runtimeChoice, &archChoice, &networkChoice, &nestedChoice, hostArch)

	// Per-OS working defaults, for the interactive path and --yes alike:
	// a mode the image cannot run or an arch it was never ported to is
	// silently wrong, so it is coerced to a working value.
	osInfo, err := osinfo.Get(osChoice)
	if err != nil {
		return err
	}
	if !osInfo.SupportsGuiMode(guiChoice) {
		guiChoice = "none"
	}
	if !osInfo.SupportsNested && nestedChoice != "off" {
		nestedChoice = "off"
	}
	if archChoice != "native" && !contains(osInfo.SupportedArches, archChoice) {
		archChoice = "native"
	}

	targetDir, err = expandDir(targetDir)
	if err != nil {
		return err
	}

	// Update configuration
	if templateChoice == "server" && len(cfg.Services) == 0 {
		if srvBytes, tErr := template.Read(filepath.Join("profiles", "server", "config.toml")); tErr == nil {
			var srvCfg config.Config
			if toml.Unmarshal(srvBytes, &srvCfg) == nil {
				cfg.Services = srvCfg.Services
				cfg.Tasks = srvCfg.Tasks
				cfg.Backup = srvCfg.Backup
				cfg.Bootstrap = srvCfg.Bootstrap
				if len(cfg.Defaults.Ports) == 0 {
					cfg.Defaults.Ports = srvCfg.Defaults.Ports
				}
				if cfg.Defaults.UpdateCommand == "" {
					cfg.Defaults.UpdateCommand = srvCfg.Defaults.UpdateCommand
				}
			}
		}
		if luaBytes, lErr := template.Read(filepath.Join("profiles", "server", "ws.lua")); lErr == nil {
			wsDir := filepath.Join(targetDir, ".ws")
			_ = os.MkdirAll(wsDir, 0755)
			luaPath := filepath.Join(wsDir, "ws.lua")
			if _, sErr := os.Stat(luaPath); sErr != nil {
				_ = os.WriteFile(luaPath, luaBytes, 0644)
			}
		}
	}
	cfg.Defaults.OS = osChoice
	cfg.Defaults.Runtime = runtimeChoice
	cfg.Defaults.GuiMode = guiChoice
	cfg.Defaults.Arch = archChoice
	cfg.Defaults.HomeMode = homeChoice
	cfg.Defaults.NestedContainerMode = nestedChoice
	cfg.Defaults.NetworkMode = networkChoice
	cfg.Defaults.ContainerName = nameChoice
	// Each OS's image carries its own shell (and terminal, when it has
	// one); the arch-flavored defaults must not leak into other OSes.
	cfg.Defaults.Shell = osInfo.DefaultShell
	if osInfo.DefaultTerminal != "" {
		cfg.Defaults.Terminal = osInfo.DefaultTerminal
	}
	cfg.Hardware.GPU = gpuChoice
	cfg.Hardware.Audio = audioChoice
	cfg.Hardware.KVM = kvmChoice
	cfg.Defaults.UpdateOnCreate = &updateChoice

	if err := cfg.Save(savePath); err != nil {
		return fmt.Errorf("saving configuration: %w", err)
	}

	fmt.Println(successStyle.Render(fmt.Sprintf("✓ Configuration successfully saved to %s (Container: %s)", savePath, nameChoice)))
	fmt.Println(dimStyle.Render("Next steps: run 'ws run' (or 'ws run -u' to update packages) or 'ws tui' to manage your container."))

	// Handle template export if requested
	if exportTemplates {
		dest := templateExportPath
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(targetDir, dest)
		}
		files, err := template.Export(template.ExportOptions{
			TargetDir: dest,
			Category:  osChoice,
			Overwrite: true,
		})
		if err != nil {
			fmt.Printf("Warning: failed to export templates: %v\n", err)
		} else {
			fmt.Println(successStyle.Render(fmt.Sprintf("✓ Exported %d template files to %s", len(files), dest)))
		}
	}

	return nil
}

// DefaultNetworkMode is the network answer for a fresh configuration: spod
// supports host networking only, while external runtimes isolate by default
// and reach the host through host-gateway aliases and published ports.
func DefaultNetworkMode(runtimeChoice string) string {
	if effectiveRuntime(runtimeChoice) == "spod" {
		return "host"
	}
	return "private"
}

// seedNetworkChoice resolves the wizard's network answer: an explicit flag
// wins, a saved config keeps the value it was written with, and a fresh
// configuration defaults to the chosen runtime's mode.
func seedNetworkChoice(flag, saved, runtimeChoice string) string {
	if mode := first(flag, saved); mode != "" {
		return mode
	}
	return DefaultNetworkMode(runtimeChoice)
}

// constrainToRuntime forces the answers a runtime cannot honor to its fixed
// values: spod runs native host-architecture images with host networking and no
// podman plumbing. Other runtimes keep the user's answers.
func constrainToRuntime(runtimeChoice string, archChoice, networkChoice, nestedChoice *string, _ string) {
	if effectiveRuntime(runtimeChoice) == "spod" {
		*archChoice = "native"
		*networkChoice = "host"
		*nestedChoice = "off"
	}
}

// gpuDescription differs by runtime: spod binds NVIDIA device nodes and has
// no CDI resolution.
func gpuDescription(effective string) string {
	if effective == "spod" {
		return "Bind /dev/dri and NVIDIA device nodes (device binds; spod has no CDI)"
	}
	return "Pass through DRI and NVIDIA graphics devices"
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstBool(value *bool, fallback bool) bool {
	if value != nil {
		return *value
	}
	return fallback
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func distroOptions() []huh.Option[string] {
	return []huh.Option[string]{
		huh.NewOption("Arch Linux (Rolling release, official repos; gcc, go, rust, zig toolchain)", "arch"),
		huh.NewOption("Ubuntu 24.04 LTS (Conservative LTS with broad package compatibility)", "ubuntu"),
		huh.NewOption("Fedora 41 (Current GCC/Clang toolchain, Wayland stack)", "fedora"),
		huh.NewOption("Alpine Linux 3.20 (Small musl image, fast cold starts)", "alpine"),
		huh.NewOption("FreeBSD 14.2 (BSD userland, CLI/headless only)", "freebsd"),
	}
}

// guiOptions offers only the modes the OS's image can actually run.
func guiOptions(osID string) []huh.Option[string] {
	d, err := osinfo.Get(osID)
	if err != nil {
		return nil
	}
	labels := map[string]string{
		"sway":   "Sway (Nested tiling Wayland desktop)",
		"labwc":  "Labwc (Nested floating desktop with taskbar)",
		"cage":   "Cage (Single-window kiosk)",
		"direct": "Direct (Host Wayland socket passthrough)",
		"none":   "None (Headless CLI only)",
	}
	var opts []huh.Option[string]
	for _, mode := range d.SupportedGuiModes {
		opts = append(opts, huh.NewOption(labels[mode], mode))
	}
	return opts
}

// archOptions offers the native port plus the ports ws can emulate with
// rootless QEMU, restricted to architectures the OS was actually ported to.
func archOptions(d osinfo.OS, hostArch string) []huh.Option[string] {
	var opts []huh.Option[string]
	if contains(d.SupportedArches, hostArch) {
		opts = append(opts, huh.NewOption(fmt.Sprintf("Native (%s host execution, full hardware performance)", hostArch), "native"))
	}
	for _, arch := range qemu.ForeignArches(hostArch) {
		if contains(d.SupportedArches, arch) {
			opts = append(opts, huh.NewOption(fmt.Sprintf("%s (Rootless QEMU user-mode emulation)", arch), arch))
		}
	}
	if len(opts) == 0 {
		// The OS supports none of the standard answers; native is the only
		// defensible pick even without an official port record.
		opts = append(opts, huh.NewOption(fmt.Sprintf("Native (%s host execution)", hostArch), "native"))
	}
	return opts
}

// runtimeChoiceList builds the wizard's runtime options from the registry:
// auto, native spod, then every discovered module id.
func runtimeChoiceList() []string {
	choices := []string{"auto", "spod"}
	choices = append(choices, runtimemod.KnownIDs()...)
	return choices
}

// runtimeSelectOptions renders the runtime picker with module metadata.
func runtimeSelectOptions() []huh.Option[string] {
	options := []huh.Option[string]{
		huh.NewOption("Auto (Embedded spod on Linux, highest-priority module elsewhere)", "auto"),
		huh.NewOption("spod (Embedded rootless engine; builds images, host networking)", "spod"),
	}
	if defs, err := runtimemod.Discover(""); err == nil {
		for _, def := range runtimemod.SortedByPriority(defs) {
			options = append(options, huh.NewOption(def.Name+" ("+def.Description+")", def.ID))
		}
	}
	return options
}

// moduleSupports reports whether a runtime choice supports a capability
// (native spod answers from its built-in behavior table).
func moduleSupports(runtimeChoice, capability string) bool {
	effective := effectiveRuntime(runtimeChoice)
	if effective == "spod" {
		return false
	}
	if def, ok := runtimemod.Lookup(effective); ok {
		return def.Capabilities.Effective(goruntime.GOOS).Bool(capability)
	}
	return false
}
