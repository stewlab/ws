package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	spodcli "github.com/stewlab/spod/pkg/cli"

	"ws/internal/config"
	"ws/internal/logging"
	"ws/internal/module"
	"ws/internal/osinfo"
	"ws/internal/qemu"
	"ws/internal/runtime"
	"ws/internal/tui"
	"ws/internal/ui"
)

var (
	// version is the release stamp, overridable at build time with
	// -X ws/internal/cli.version=...; every other build reports its true
	// state through buildVersion instead of pretending a release exists.
	version = "dev"
	// spodVersion names the embedded spod engine when the build stamped
	// it (-X ws/internal/cli.spodVersion); empty for plain builds.
	spodVersion string

	// Flags
	flagConfigPath       string
	flagContainerfile    string
	flagEntrypoint       string
	flagProfile          string
	flagOS               string
	flagDistro           string
	flagArch             string
	flagGuiMode          string
	flagHomeMode         string
	flagNetworkMode      string
	flagNestedContainers string
	flagRuntime          string
	flagRuntimeBin       string
	flagLogLevel         string
	flagForceBuild       bool
	flagRebuild          bool
	flagEphemeral        bool
	flagDetach           bool
	flagShellOnly        bool
	flagDryRun           bool
	flagRecreate         bool
	flagUpdate           bool
	flagUpdateCommand    string
	flagPorts            []string
	flagExtraMounts      []string
	flagExtraEnvs        []string
)

// findWorkspaceRoot is the current directory. ws never adopts an ancestor's
// .ws, .git, or an inherited $WORKSPACE (every ws container exports one), so
// a directory without .ws is its own workspace.
func findWorkspaceRoot() string {
	return logging.CurrentDir()
}

// buildVersion reports the release stamp when the build set one, and
// otherwise derives dev-<commit> from the Go toolchain's VCS stamp, which
// `go build` records for any checkout with usable git metadata. Sources
// without one (the container build from a submodule or worktree pointer,
// or a tarball) stay "dev".
func buildVersion() string {
	if version != "dev" {
		return version
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	var rev string
	dirty := false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if v, ok := vcsVersion(rev, dirty); ok {
		return v
	}
	return version
}

// vcsVersion shortens a full VCS revision into the dev-<commit> form,
// reporting false when no usable revision was recorded.
func vcsVersion(rev string, dirty bool) (string, bool) {
	if len(rev) < 7 {
		return "", false
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		return "dev-" + rev + "-dirty", true
	}
	return "dev-" + rev, true
}

// versionInfo is the podman-style build table: one fact per line, only
// the facts the build actually carries.
type versionInfo struct {
	Version   string
	GoVersion string
	Commit    string
	Built     string
	GOOS      string
	GOARCH    string
}

func collectVersionInfo() versionInfo {
	vi := versionInfo{
		Version:   buildVersion(),
		GoVersion: goruntime.Version(),
		GOOS:      goruntime.GOOS,
		GOARCH:    goruntime.GOARCH,
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				vi.Commit = s.Value
			case "vcs.time":
				if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
					vi.Built = t.Format("Mon Jan 2 15:04:05 2006")
				} else {
					vi.Built = s.Value
				}
			}
		}
	}
	return vi
}

func (v versionInfo) table() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-14s%s\n", "Version:", v.Version)
	fmt.Fprintf(&b, "%-14s%s\n", "Go Version:", v.GoVersion)
	if v.Commit != "" {
		fmt.Fprintf(&b, "%-14s%s\n", "Git Commit:", v.Commit)
	}
	if v.Built != "" {
		fmt.Fprintf(&b, "%-14s%s\n", "Built:", v.Built)
	}
	fmt.Fprintf(&b, "%-14s%s/%s\n", "OS/Arch:", v.GOOS, v.GOARCH)
	return b.String()
}

// Execute runs the Cobra CLI or launches the TUI if invoked interactively without arguments.
func Execute() {
	wsRoot := findWorkspaceRoot()

	rootCmd := &cobra.Command{
		Use:           "ws",
		Version:       buildVersion(),
		SilenceUsage:  true,
		SilenceErrors: true,
		Short:         "Portable workspace & container manager — Multi-OS, Wayland GUI & Rootless QEMU",
		Long: `ws is a standalone workspace and container manager supporting multiple operating systems
(Arch, Ubuntu, Fedora, Alpine, FreeBSD), display isolation (Wayland: Sway/Labwc/Cage, X11 incl. macOS via XQuartz),
declarative TOML profiles, and rootless QEMU user-mode cross-architecture emulation.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// If run interactively without subcommands, launch the TUI.
			fi, err := os.Stdin.Stat()
			isTerminal := (err == nil && (fi.Mode()&os.ModeCharDevice) != 0)
			if isTerminal {
				// First contact in a directory without a workspace: point the
				// novice at the two-command path instead of a silent dashboard.
				if config.FindConfigFile(wsRoot) == "" {
					fmt.Fprintln(os.Stderr, ui.Hint.Render("[ws] No workspace here yet — run 'ws init' to create one, then 'ws run' to start it."))
				}
				action, err := tui.LaunchTUI(wsRoot, flagProfile, buildVersion(), spodVersion)
				if err != nil {
					return err
				}
				switch action {
				case "run":
					return executeRun(wsRoot, cmd, nil, false)
				case "run-update":
					flagUpdate = true
					return executeRun(wsRoot, cmd, nil, false)
				case "recreate":
					// The TUI shortcut must not inherit --recreate's implicit
					// consent: discarding the container layer gets the same
					// interactive gate as the CLI drift path (campaign G4).
					if ok, _ := promptYesNo("[ws] Recreating discards the container layer (named volumes are kept). Continue? [y/N] "); !ok {
						return fmt.Errorf("recreate cancelled")
					}
					flagRecreate = true
					return executeRun(wsRoot, cmd, nil, false)
				case "recreate-update":
					if ok, _ := promptYesNo("[ws] Recreating discards the container layer (named volumes are kept). Continue? [y/N] "); !ok {
						return fmt.Errorf("recreate cancelled")
					}
					flagRecreate = true
					flagUpdate = true
					return executeRun(wsRoot, cmd, nil, false)
				}
				return nil
			}
			return cmd.Help()
		},
	}

	// Colorize help template when stdout is an interactive terminal
	stdoutFi, _ := os.Stdout.Stat()
	if stdoutFi != nil && (stdoutFi.Mode()&os.ModeCharDevice) != 0 {
		rootCmd.SetHelpTemplate("\033[1;36mUsage:\033[0m{{if .Runnable}}\n  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}\n  {{.CommandPath}} [command]{{end}}{{if .Long}}\n\n\033[1;36mDescription:\033[0m\n{{.Long | trimTrailingWhitespaces}}{{end}}{{if gt (len .Aliases) 0}}\n\n\033[1;36mAliases:\033[0m\n  {{.NameAndAliases}}{{end}}{{if .HasExample}}\n\n\033[1;36mExamples:\033[0m\n{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}\n\n\033[1;36mAvailable Commands:\033[0m{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name \"help\"))}}\n  \033[1;32m{{rpad .Name .NamePadding }}\033[0m {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}\n\n\033[1;36m{{.Title}}\033[0m{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name \"help\")))}}\n  \033[1;32m{{rpad .Name .NamePadding }}\033[0m {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}\n\n\033[1;36mAdditional Commands:\033[0m{{range $cmds}}{{if (and (eq .GroupID \"\") (or .IsAvailableCommand (eq .Name \"help\")))}}\n  \033[1;32m{{rpad .Name .NamePadding }}\033[0m {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}\n\n\033[1;36mFlags:\033[0m\n{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}\n\n\033[1;36mGlobal Flags:\033[0m\n{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}\n\n\033[1;36mAdditional help topics:\033[0m{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}\n  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}\n\nUse \"\033[1;32m{{.CommandPath}} [command] --help\033[0m\" for more information about a command.\n{{end}}")
	}

	rootCmd.PersistentFlags().StringVarP(&flagConfigPath, "config", "C", "", "Path to config file (.ws/config.toml, full or relative path)")
	rootCmd.PersistentFlags().StringVarP(&flagProfile, "profile", "p", "", "Named profile to activate from config.toml")
	rootCmd.PersistentFlags().StringVar(&flagRuntime, "runtime", "", "Runtime module id (auto, spod, or one from `ws runtime list`) or /path/to/bin")
	rootCmd.PersistentFlags().StringVar(&flagRuntimeBin, "runtime-bin", "", "Custom container runtime executable path override")
	rootCmd.PersistentFlags().StringVar(&flagLogLevel, "log-level", "", "Log level (debug, info, warn, error)")

	// One constructor per command; each lives in its own cmd_*.go file.
	rootCmd.AddCommand(newTUICommand(wsRoot))
	rootCmd.AddCommand(newInitCommand(wsRoot))
	rootCmd.AddCommand(newRunCommand(wsRoot))
	rootCmd.AddCommand(newStartCommand(wsRoot))
	rootCmd.AddCommand(newStopCommand(wsRoot))
	rootCmd.AddCommand(newRenameCommand(wsRoot))
	rootCmd.AddCommand(newStatusCommand(wsRoot))
	rootCmd.AddCommand(newLogsCommand(wsRoot))
	rootCmd.AddCommand(newRecreateCommand(wsRoot))
	rootCmd.AddCommand(newCleanCommand(wsRoot))
	rootCmd.AddCommand(newRmCommand(wsRoot))
	rootCmd.AddCommand(newTemplateCommand(wsRoot))
	rootCmd.AddCommand(newOSCommand(wsRoot))
	rootCmd.AddCommand(newVolumeCommand(wsRoot))
	rootCmd.AddCommand(newConfigCommand(wsRoot))
	rootCmd.AddCommand(newDoctorCommand(wsRoot))
	rootCmd.AddCommand(newMigrateCommand(wsRoot))
	rootCmd.AddCommand(newQemuCommand(wsRoot))
	rootCmd.AddCommand(newVersionCommand(wsRoot))
	rootCmd.AddCommand(newLuaCommand(wsRoot))
	rootCmd.AddCommand(newTaskCommand(wsRoot))
	rootCmd.AddCommand(newBootstrapCommand(wsRoot))
	legacyServiceCmd := newServiceCommand(wsRoot)
	legacyServiceCmd.Deprecated = "use 'ws module' instead"
	legacyServiceCmd.Hidden = true
	rootCmd.AddCommand(legacyServiceCmd)
	rootCmd.AddCommand(newBackupCommand(wsRoot))
	rootCmd.AddCommand(newBackupVerifyCommand(wsRoot))
	rootCmd.AddCommand(newModuleCommand(wsRoot))
	rootCmd.AddCommand(newRuntimeCommand(wsRoot))
	rootCmd.AddCommand(newSecurityCommand(wsRoot))
	rootCmd.AddCommand(newExposeCommand(wsRoot))
	rootCmd.AddCommand(newRemoteCommand(wsRoot))
	rootCmd.AddCommand(newWebCommand(wsRoot))
	rootCmd.AddCommand(newTokenCommand(wsRoot))
	rootCmd.AddCommand(newProxyCommand(wsRoot))
	rootCmd.AddCommand(newWasmCommand(wsRoot))

	// Embedded standalone spod command on Linux; unsupported-platform stub elsewhere.
	initSpod(rootCmd)
	addStorageCommand(rootCmd, wsRoot)
	attachLuaUserCommands(rootCmd, wsRoot)

	spodcli.StyleHelp(rootCmd)

	// Persistent application log (.ws/logs/ws.log): one entry per invocation
	// plus its outcome. spod passthrough and completion are not logged.
	logSource, logged := "cli", len(os.Args) > 1 && os.Args[1] != "spod" && os.Args[1] != "__complete" && os.Args[1] != "completion"
	if len(os.Args) > 1 && (os.Args[1] == "web" || os.Args[1] == "tui") {
		logSource = os.Args[1]
	}
	if len(os.Args) == 1 {
		logSource, logged = "tui", true
	}
	started := time.Now()
	if logged {
		logging.Info(wsRoot, logSource, "start: ws %s (version %s)", strings.Join(os.Args[1:], " "), buildVersion())
	}

	if err := rootCmd.Execute(); err != nil {
		var exitSt *exitStatusError
		isSilent := errors.As(err, &exitSt) && exitSt.silent
		if !isSilent {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		if logged {
			if isSilent {
				logging.Info(wsRoot, logSource, "exited with status %d after %s", spodExitCode(err), time.Since(started).Round(time.Millisecond))
			} else {
				logging.Error(wsRoot, logSource, "failed after %s: %v", time.Since(started).Round(time.Millisecond), err)
			}
		}
		// A re-executed spod CLI reports its own errors before exiting; only
		// log when the failure came from ws itself rather than the child.
		var exitErr *exec.ExitError
		if !isSilent && !errors.As(err, &exitErr) && !strings.Contains(err.Error(), "last_error.log") {
			logging.LogError(wsRoot, fmt.Sprintf("Command failed: %s", strings.Join(os.Args, " ")), err)
		}
		os.Exit(spodExitCode(err))
	}
	if logged {
		logging.Info(wsRoot, logSource, "ok after %s", time.Since(started).Round(time.Millisecond))
	}
}

func setupRunFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&flagOS, "os", "", "Container OS / distribution (arch, ubuntu, fedora, alpine, freebsd)")
	cmd.Flags().StringVar(&flagDistro, "distro", "", "Deprecated alias for --os")
	_ = cmd.Flags().MarkHidden("distro")
	cmd.Flags().StringVar(&flagArch, "arch", "", "Target architecture (native, x86_64/amd64, aarch64/arm64, riscv64)")
	cmd.Flags().StringVar(&flagGuiMode, "gui", "", "GUI mode (sway, labwc, cage, direct, x11, none)")
	cmd.Flags().StringVar(&flagHomeMode, "home", "", "Home mode (isolated, host, none)")
	cmd.Flags().StringVar(&flagNetworkMode, "net", "", "Network mode (private, host; spod requires host)")
	cmd.Flags().StringVar(&flagNestedContainers, "nested-containers", "", "Nested container mode (nested, shared, off)")
	cmd.Flags().StringVar(&flagNestedContainers, "podman", "", "Deprecated alias for --nested-containers")
	_ = cmd.Flags().MarkHidden("podman")
	cmd.Flags().StringVar(&flagContainerfile, "containerfile", "", "Custom Containerfile path (full or relative)")
	cmd.Flags().StringVar(&flagEntrypoint, "entrypoint", "", "Custom entrypoint script path (full or relative)")
	cmd.Flags().BoolVarP(&flagEphemeral, "ephemeral", "e", false, "Ephemeral session (--rm)")
	cmd.Flags().BoolVarP(&flagDetach, "detach", "d", false, "Start container in background without attaching")
	cmd.Flags().BoolVar(&flagShellOnly, "shell", false, "Drop directly into shell without kiosk")
	cmd.Flags().BoolVar(&flagDryRun, "dry-run", false, "Print generated command without running")
	cmd.Flags().BoolVar(&flagRecreate, "recreate", false, "Recreate container before running")
	cmd.Flags().BoolVar(&flagForceBuild, "build", false, "Force rebuild of container image")
	cmd.Flags().BoolVar(&flagRebuild, "rebuild", false, "Rebuild container image")
	cmd.Flags().BoolVarP(&flagUpdate, "update", "u", false, "Update all container OS and software packages on startup")
	cmd.Flags().StringVar(&flagUpdateCommand, "update-command", "", "Custom command to run when updating container packages (overrides update_command in config)")
	cmd.Flags().StringSliceVar(&flagPorts, "publish", nil, "Publish container port(s) to host (e.g. 2222:2222, 3000)")
	cmd.Flags().StringSliceVar(&flagPorts, "port", nil, "Alias for --publish")
	cmd.Flags().StringArrayVarP(&flagExtraMounts, "volume", "v", nil, "Additional bind mounts (src:dst[:opts])")
	cmd.Flags().StringArrayVarP(&flagExtraEnvs, "env", "E", nil, "Additional environment variables (KEY=VAL)")
}

func resolveRuntimeFlag() string {
	return runtime.Preference(flagRuntime, flagRuntimeBin)
}

func resolveContext(wsRoot string, args []string) (*config.ResolvedProfile, *runtime.HostInfo, error) {
	if flagOS != "" && flagDistro == "" {
		flagDistro = flagOS
	} else if flagDistro != "" && flagOS == "" {
		flagOS = flagDistro
	}

	cfg, err := config.Load(flagConfigPath, wsRoot)
	if err != nil {
		return nil, nil, err
	}
	// Enabled modules expand into the config before the profile resolves so
	// their ports join the profile (on VM engines, published ports are the
	// only way a module service is reachable from this machine) and their
	// services/tasks are visible to every command, not just the service
	// engine. In-memory only: nothing here is written back to config.toml.
	_ = module.ApplyToConfig(wsRoot, cfg)
	profName := flagProfile
	if profName == "" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		profName = args[0]
	}
	if profName == "" && flagDistro != "" {
		if _, ok := cfg.Profiles[flagDistro]; ok {
			profName = flagDistro
		}
	}
	prof, err := cfg.Resolve(profName)
	if err != nil {
		return nil, nil, err
	}
	applyFlagOverrides(prof)
	if prof.ContainerName == "" {
		// Configurations without an explicit container name derive it from
		// the workspace directory.
		prof.ContainerName = config.DefaultContainerName(wsRoot)
	}
	if prof.ImageName == "" {
		// The image tag derives from the directory and, for repositories,
		// the current branch.
		prof.ImageName = config.DefaultImageName(wsRoot)
	}

	runtime.SetVolumeHelperImage(cfg.VolumeHelperImage)
	config.WarnDeprecationsOnce(wsRoot, cfg.Deprecations)
	runtimePref := runtime.Preference(prof.Runtime, prof.RuntimeBin)
	if flagRuntime != "" {
		runtimePref = flagRuntime
	}
	if flagRuntimeBin != "" {
		runtimePref = runtime.Preference(prof.Runtime, flagRuntimeBin)
	}
	host, err := runtime.DetectHost(runtimePref)
	if err != nil {
		return nil, nil, err
	}
	return prof, host, nil
}

// missingImageHint describes how an absent workspace image will appear:
// every runtime builds it from its Containerfile on first run.
func missingImageHint() string {
	return "missing (will be built on first run)"
}

// resolveWorkspacePath expands a config value that may be absolute, ~-rooted,
// or workspace-relative into a concrete path.
func resolveWorkspacePath(value, wsRoot string) string {
	if filepath.IsAbs(value) {
		return value
	}
	if strings.HasPrefix(value, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, value[2:])
		}
	}
	if wsRoot != "" {
		return filepath.Join(wsRoot, value)
	}
	return value
}

// ensureHomeMountSources creates missing mount sources that live under the
// invoking user's home. The default config mounts ~/.local/share/stewlab
// and ~/.agents/skills so host and container tooling share state; without
// this, a fresh host silently skipped them (BuildRunArgs mounts only what
// exists) and the "shared" directories never came into being. Sources
// outside $HOME are left alone — ws must not invent paths like /run/media.
func ensureHomeMountSources(h *runtime.HostInfo, mountLists ...[]config.MountSpec) {
	if h == nil || h.HomeDir == "" {
		return
	}
	for _, list := range mountLists {
		for _, m := range list {
			if m.Source == "" {
				continue
			}
			src := m.Source
			switch {
			case src == "~":
				src = h.HomeDir
			case strings.HasPrefix(src, "~/"):
				src = filepath.Join(h.HomeDir, src[2:])
			case strings.HasPrefix(src, h.HomeDir+string(filepath.Separator)):
				// already absolute under $HOME
			default:
				continue
			}
			if _, err := os.Stat(src); err != nil {
				if mkErr := os.MkdirAll(src, 0o755); mkErr == nil {
					fmt.Printf("[ws] Created mount source %s\n", src)
				}
			}
		}
	}
}

// ensureHomeVolumeDir prepares the home volume directory for home_volume dir
// mode before a container is created with it: it migrates a legacy
// engine-managed <container>-home named volume into the directory (one-time,
// first run after the location setting appeared or changed), then makes sure
// the directory exists for the bind mount. Ambiguous state — both the named
// volume and a non-empty directory — fails fast instead of guessing which
// copy holds the real data.
func ensureHomeVolumeDir(wsRoot string, prof *config.ResolvedProfile, host *runtime.HostInfo) error {
	if prof.HomeMode != "isolated" {
		return nil
	}
	dir := prof.HomeVolumeDir()
	if dir == "" {
		return nil // engine mode: nothing on disk to prepare
	}
	legacy := config.HomeVolumeName(prof.ContainerName)
	if runtime.VolumeExists(host.RuntimeBin, host.RuntimeName, legacy) {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() && !dirIsEmpty(dir) {
			return fmt.Errorf(
				"home volume data exists in two places: engine volume %s and directory %s — move one aside (ws volume backup/restore can copy between them), then re-run",
				legacy, dir)
		}
		fmt.Printf("[ws] Home volumes now live in the workspace: migrating %s into %s...\n", legacy, dir)
		if err := runtime.MigrateVolumeToDir(host.RuntimeBin, host.RuntimeName, legacy, dir); err != nil {
			return fmt.Errorf("migrating home volume %s to %s: %w (engine volume left untouched)", legacy, dir, err)
		}
		if err := runtime.RemoveVolume(host.RuntimeBin, host.RuntimeName, legacy, false); err != nil {
			fmt.Printf("[ws] Warning: data now lives in %s, but removing legacy volume %s failed: %v\n", dir, legacy, err)
		} else {
			fmt.Printf("[ws] Migrated home volume data to %s (engine volume %s removed).\n", dir, legacy)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating home volume directory %s: %w", dir, err)
	}
	return nil
}

// dirIsEmpty reports whether a directory exists and holds no entries.
func dirIsEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) == 0
}

// stagePackagesFile copies a profile's packages_file over the build
// context's packages.txt so starter profiles can ship their own package
// set without ejecting a whole recipe. Workspace recipes (a Containerfile
// under .ws/container/os/… or the legacy spellings) and explicit
// --containerfile builds own their packages.txt by construction and are
// left untouched. The built-in template context is re-exported on every
// build, so the copy is safe to repeat.
func stagePackagesFile(prof *config.ResolvedProfile, d osinfo.OS, wsRoot, buildCtx string) error {
	if prof.PackagesFile == "" || prof.Containerfile != "" || d.HasWorkspaceRecipe(wsRoot) {
		return nil
	}
	src := resolveWorkspacePath(prof.PackagesFile, wsRoot)
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("reading packages_file %s: %w", prof.PackagesFile, err)
	}
	dst := filepath.Join(buildCtx, "packages.txt")
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return fmt.Errorf("staging packages_file into %s: %w", dst, err)
	}
	return nil
}

// stdinIsTerminal reports whether stdin is an interactive terminal, gating
// prompts: scripts and pipes must never block on a question.
func stdinIsTerminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

// promptYesNo asks an interactive yes/no question and defaults to No on an
// empty answer. Callers gate on stdinIsTerminal so scripts are never
// blocked on a question.
func promptYesNo(question string) (bool, error) {
	fmt.Print(question)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && answer == "" {
		return false, fmt.Errorf("reading confirmation: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

// confirmRecreate asks for consent before discarding a container's layer
// (home volume data survives). --recreate and --ephemeral are the explicit
// overrides; interactively the answer defaults to keeping the container;
// without a terminal there is no way to consent, so the run refuses and
// names the flag to use.
func confirmRecreate(reason, containerName string) (bool, error) {
	if flagRecreate || flagEphemeral {
		return true, nil
	}
	if !stdinIsTerminal() {
		return false, fmt.Errorf(
			"container %s must be recreated (%s); re-run with --recreate to replace it — the container layer is discarded, home volume data is kept",
			containerName, reason)
	}
	return promptYesNo(fmt.Sprintf("[ws] Recreating discards %s's container layer (home volume data is kept). Continue? [y/N] ", containerName))
}

func applyFlagOverrides(prof *config.ResolvedProfile) {
	osChoice := flagOS
	if flagDistro != "" {
		osChoice = flagDistro // --distro is an alias for --os
	}
	if osChoice != "" {
		prof.OS = osChoice
	}
	if flagArch != "" {
		prof.Arch = qemu.NormalizeArch(flagArch)
	}
	if flagGuiMode != "" {
		prof.GuiMode = flagGuiMode
	}
	if flagHomeMode != "" {
		prof.HomeMode = flagHomeMode
	}
	if flagNetworkMode != "" {
		prof.NetworkMode = flagNetworkMode
	}
	if flagNestedContainers != "" {
		prof.NestedContainerMode = flagNestedContainers
	}
	if flagRuntime != "" {
		prof.Runtime = flagRuntime
	}
	if flagRuntimeBin != "" {
		prof.RuntimeBin = flagRuntimeBin
	}
	if flagContainerfile != "" {
		prof.Containerfile = flagContainerfile
	}
	if flagEntrypoint != "" {
		prof.Entrypoint = flagEntrypoint
	}
	if len(flagPorts) > 0 {
		prof.Ports = append([]string{}, flagPorts...)
	}
}

// guiDisplayHints reports why the configured GUI mode cannot attach on this
// host, as user-facing lines printed before the session starts. Empty means
// the mode has what it needs (or ws cannot tell either way). The point is
// naming the config key and the fix: without this, the failure surfaces from
// inside the kiosk wrapper as "no compositor socket", which says nothing
// about .ws/config.toml. Exception: x11 on darwin always prints the xhost
// reminder, because the XQuartz grant is volatile (lost on every restart)
// and its absence is the #1 "cannot open display" cause.
//
// hintGOOS is a test seam so the platform matrix is exercised on any GOOS.
var hintGOOS = goruntime.GOOS

func guiDisplayHints(guiMode string, h *runtime.HostInfo) []string {
	const headless = `For a headless session run "ws run --gui none", or set gui_mode = "none" in .ws/config.toml.`
	const macosX11 = `For GUI apps on macOS run "ws run --gui x11" (XQuartz X11) — see docs/macos-gui.md.`
	if guiMode == "none" || guiMode == "" {
		return nil
	}
	if hintGOOS == "windows" {
		return []string{
			fmt.Sprintf("gui_mode %q is not supported on Windows (no display server ws can attach to).", guiMode),
			headless,
		}
	}
	switch guiMode {
	case "sway", "labwc", "cage", "direct":
		if !h.HasWayland {
			lines := []string{
				fmt.Sprintf("gui_mode %q attaches to a host Wayland session, but no Wayland socket was detected on this host.", guiMode),
			}
			if hintGOOS == "darwin" {
				lines = append(lines, macosX11)
			}
			return append(lines, headless)
		}
	case "x11":
		if hintGOOS == "darwin" {
			switch {
			case !h.X11Installed:
				return []string{
					fmt.Sprintf("gui_mode %q displays through XQuartz, which is not installed on this Mac.", guiMode),
					`Install it with "brew install --cask xquartz", then log out and back in to finish the install.`,
					headless,
				}
			case !h.HasX11Display:
				return []string{
					fmt.Sprintf("gui_mode %q needs XQuartz's X server, but it is not reachable (DISPLAY is unset — a fresh install finishes at the next logout/login).", guiMode),
					`In XQuartz enable Settings → Security → "Allow connections from network clients", fully quit (⌘Q) and reopen it, then verify: lsof -i :6000`,
					`Before connecting a container, authorize the bridge on the host:  xhost + 127.0.0.1   (re-run after every XQuartz restart; never bare "xhost +")`,
					headless,
				}
			default:
				return []string{
					`GUI via XQuartz — if apps report "cannot open display", run on the host:  xhost + 127.0.0.1   (never bare "xhost +")`,
				}
			}
		}
		// Linux: unix-socket passthrough is the normal path; a DISPLAY
		// without a socket means a TCP-only X server (DISPLAY carries it).
		if !h.HasX11Socket && !h.HasX11Display {
			return []string{
				fmt.Sprintf("gui_mode %q passes through the host X11 display, but no X server was detected on this host.", guiMode),
				headless,
			}
		}
		if !h.HasX11Socket {
			return []string{
				`GUI via host X11 TCP — if access is denied, run on the host:  xhost +SI:localuser:$USER`,
			}
		}
	}
	return nil
}

func executeRun(wsRoot string, cmd *cobra.Command, args []string, _ bool) error {
	var profArgs []string
	var customCommand []string
	dashIdx := -1
	if cmd != nil {
		dashIdx = cmd.ArgsLenAtDash()
	}
	if dashIdx != -1 {
		profArgs = args[:dashIdx]
		customCommand = args[dashIdx:]
	} else {
		found := false
		for i, a := range args {
			if a == "--" && i+1 < len(args) {
				profArgs = args[:i]
				customCommand = args[i+1:]
				found = true
				break
			}
		}
		if !found {
			profArgs = args
		}
	}

	if flagOS != "" && flagDistro == "" {
		flagDistro = flagOS
	}

	prof, host, err := resolveContext(wsRoot, profArgs)
	if err != nil {
		return err
	}

	// Gate every downstream step on the engine actually being reachable:
	// a stopped podman machine used to surface as a misleading "image
	// missing → build → dial tcp refused" cascade (user-reported).
	if err := runtime.EnsureEngineReachable(host); err != nil {
		return err
	}

	// Gate on the namespace creations a spod start needs (AppArmor on
	// Ubuntu 23.10+ denies them): a build takes minutes and would end in
	// the engine's opaque EPERM, so refuse here with the remedies instead.
	if host.RuntimeName == "spod" && runtime.NativeSpodSupported {
		if err := runtime.CheckSpodUserns(); err != nil {
			if errors.Is(err, runtime.ErrUsernsBlocked) {
				return err
			}
			fmt.Fprintf(os.Stderr, "[ws] userns probe inconclusive (%v); continuing and letting the engine report.\n", err)
		}
	}

	// Machine-backed engines expose their VM's real share list; share-root
	// gating below follows it instead of the stock defaults.
	runtime.ConfigureShareProbe(host)

	if config.FindConfigFile(wsRoot) == "" {
		fmt.Fprintln(os.Stderr, ui.Hint.Render(fmt.Sprintf("[ws] No configuration found in %s — using built-in defaults (os=%s, runtime=%s).", wsRoot, prof.OS, host.RuntimeName)))
		fmt.Fprintln(os.Stderr, ui.Hint.Render("[ws] Run 'ws init' to customize; the container starts anyway."))
	}

	// A GUI mode the host cannot display is a config problem, not an
	// engine problem — say so before the kiosk wrapper fails on its own.
	for _, line := range guiDisplayHints(prof.GuiMode, host) {
		fmt.Fprintf(os.Stderr, "[ws] %s\n", line)
	}

	if flagEphemeral {
		// One-off runs must not touch the persistent container: engines
		// either reject the clashing name or silently replace it. A
		// throwaway name keeps --rm cleanup self-contained. The home
		// volume follows the container name, so an isolated home here
		// would leak one empty named volume per run — a one-off has no
		// use for a persistent home anyway.
		clone := *prof
		clone.ContainerName = fmt.Sprintf("%s-eph-%d", prof.ContainerName, time.Now().Unix())
		clone.HomeMode = "none"
		prof = &clone
	}

	// spod has no cross-architecture story: warn instead of silently
	// running a native image for an arm64/riscv64 profile.
	if host.RuntimeName == "spod" && qemu.NormalizeArch(prof.Arch) != qemu.NormalizeArch("native") {
		fmt.Fprintf(os.Stderr, "[ws] spod runs native-architecture images only; ignoring arch=%s (foreign arch needs a runtime module with multi-arch support).\n", prof.Arch)
	}

	d, err := osinfo.Get(prof.OS)
	if err != nil {
		return err
	}

	imageTag := prof.ImageName

	// Fail fast when the workspace root cannot be bind-mounted (outside
	// the engine's VM shares, or on a filesystem the VM cannot serve):
	// before any image build or drift work, which would otherwise be
	// wasted minutes ending in the engine's cryptic error.
	if err := runtime.CheckBindVisible(wsRoot); err != nil {
		return err
	}

	// Drift detection: hash the image recipe and the creation-baked config
	// so edits rebuild the image and flag the container for recreation.
	cfData, pkgsData, hasRecipe := d.ContainerfileSources(prof.Containerfile, wsRoot)
	if hasRecipe && prof.PackagesFile != "" && !d.HasWorkspaceRecipe(wsRoot) && prof.Containerfile == "" {
		// A profile packages_file layers onto the built-in template build;
		// its bytes occupy the same hash slot as the template's own
		// packages.txt so editing it triggers drift like any recipe edit.
		if b, err := os.ReadFile(resolveWorkspacePath(prof.PackagesFile, wsRoot)); err == nil {
			pkgsData = b
		}
	}
	currentRecipe := ""
	if hasRecipe {
		currentRecipe = config.RecipeHash(cfData, pkgsData)
	}
	currentFingerprint := config.ContainerFingerprint(prof, host.RuntimeName, imageTag, currentRecipe)
	runStates, stateErr := config.LoadState(wsRoot)
	if stateErr != nil {
		// A corrupt state file must not block the run; treat it as absent.
		fmt.Fprintf(os.Stderr, "[ws] Ignoring unreadable run state: %v\n", stateErr)
		runStates = map[string]config.RunState{}
	}
	prevRun := runStates[prof.Name]

	// Check if image exists; build if missing or requested (skip in dry-run
	// mode). A missing spod image is first imported from an external
	// engine's storage when it was already built there — never when the
	// recipe changed, because the external copy may predate the change.
	recipeDrift := !flagDryRun && hasRecipe && prevRun.ImageInputs != "" &&
		currentRecipe != prevRun.ImageInputs &&
		!flagForceBuild && !flagRebuild &&
		runtime.ImageExists(host.RuntimeBin, host.RuntimeName, imageTag)
	if recipeDrift && prof.Recreate == "off" {
		fmt.Printf("[ws] Image recipe changed; skipping rebuild (recreate = \"off\").\n")
		recipeDrift = false
	} else if recipeDrift {
		fmt.Printf("[ws] Image recipe changed (Containerfile or packages.txt) — rebuilding %s...\n", imageTag)
	}
	needImage := !flagDryRun && (flagForceBuild || flagRebuild || recipeDrift || !runtime.ImageExists(host.RuntimeBin, host.RuntimeName, imageTag))
	if needImage && !recipeDrift && host.RuntimeName == "spod" && !flagForceBuild && !flagRebuild && runtime.ImportExternalImage(host.RuntimeBin, imageTag) {
		needImage = false
	}
	if needImage {
		cfPath, buildCtx, err := d.ResolveContainerfilePath(prof.Containerfile, wsRoot)
		if err != nil {
			return err
		}
		if err := stagePackagesFile(prof, d, wsRoot, buildCtx); err != nil {
			return err
		}
		if err := runtime.BuildOrPullImage(host.RuntimeBin, host.RuntimeName, cfPath, buildCtx, imageTag, d.BaseImage, runtime.PlatformBuildArgs(host, prof)...); err != nil {
			logging.LogError(wsRoot, fmt.Sprintf("Prepare image %s", imageTag), err)
			return fmt.Errorf("preparing container image %s: %w", imageTag, err)
		}
	}

	// Parse extra mounts
	var parsedMounts []config.MountSpec
	for _, m := range flagExtraMounts {
		spec, err := config.ParseMountSpec(m)
		if err != nil {
			return err
		}
		parsedMounts = append(parsedMounts, spec)
	}

	// Parse extra envs
	// Mount sources under the invoking user's home must exist before the
	// argv is built — BuildRunArgs mounts only what is on disk, so the
	// default shared-state dirs (~/.local/share/stewlab, ~/.agents/skills)
	// were silently skipped on fresh hosts and never came into being.
	ensureHomeMountSources(host, prof.Mounts, parsedMounts)
	parsedEnvs := make(map[string]string)
	for _, e := range flagExtraEnvs {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			parsedEnvs[parts[0]] = parts[1]
		}
	}

	// Check existing container status. Dry-run tolerates a failing engine:
	// it only builds argv, and the capability gates downstream produce the
	// actionable error — a real engine probe (apple-container without
	// `container system start`) would otherwise mask them with raw XPC noise.
	st, err := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName)
	if err != nil {
		if !flagDryRun {
			return err
		}
		st = runtime.ContainerStatus{}
		fmt.Fprintln(os.Stderr, ui.Warn.Render(fmt.Sprintf("[ws] Engine probe failed during --dry-run (%v) — building argv without live state.", err)))
	}

	imageMismatch := false
	if st.Exists && st.Image != "" && imageTag != "" {
		imgClean := strings.TrimPrefix(st.Image, "docker.io/")
		tagClean := strings.TrimPrefix(imageTag, "docker.io/")
		if !strings.Contains(imgClean, tagClean) && !strings.Contains(tagClean, imgClean) {
			imageMismatch = true
			st.NeedsRecreate = true
		}
	}

	// Config drift: the creation-baked fingerprint changed since the
	// container was created (mounts, environment, hardware, image recipe).
	configDrift := !flagDryRun && st.Exists &&
		prevRun.ContainerHash != "" && prevRun.ContainerHash != currentFingerprint
	if configDrift {
		switch prof.Recreate {
		case "off":
			fmt.Printf("[ws] Configuration changed since the container was created; keeping the stale container (recreate = \"off\").\n")
			configDrift = false
		case "auto":
			fmt.Printf("[ws] Configuration changed since the container was created — recreating (recreate = \"auto\").\n")
			flagRecreate = true
		default: // "" or "ask": surface the drift and confirm below
			st.NeedsRecreate = true
		}
	}

	if (flagRecreate || flagEphemeral || imageMismatch || configDrift || (st.Exists && !st.Running && st.NeedsRecreate)) && st.Exists {
		reason := "configuration changed"
		if imageMismatch {
			fmt.Printf("[ws] Existing container %s was created with image %s, but requested image is %s.\n", prof.ContainerName, st.Image, imageTag)
			reason = "image changed"
		} else if configDrift {
			fmt.Printf("[ws] Configuration of %s changed since the container was created (mounts, environment, hardware, or image recipe).\n", prof.ContainerName)
		} else if st.NeedsRecreate && !flagRecreate {
			fmt.Printf("[ws] Existing container %s predates keep-alive daemon (was created with legacy entrypoint).\n", prof.ContainerName)
			reason = "legacy entrypoint"
		} else {
			fmt.Printf("[ws] Existing container %s is marked for recreation.\n", prof.ContainerName)
		}
		// Recreating discards the container layer (home volume data
		// survives); it needs an explicit override or an interactive
		// confirmation.
		if !flagRecreate && !flagEphemeral {
			confirmed, cerr := confirmRecreate(reason, prof.ContainerName)
			if cerr != nil {
				return cerr
			}
			if !confirmed {
				fmt.Println("[ws] Keeping the existing container. Re-run with --recreate to replace it.")
				return nil
			}
		}
		if !flagDryRun {
			_ = runtime.RemoveContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName, true)
		}
		st.Exists = false
		st.Running = false
	}

	// Extra mounts/envs are baked in at creation; attaching to an existing
	// container ignores them.
	if st.Exists && (len(parsedMounts) > 0 || len(parsedEnvs) > 0) {
		fmt.Printf("[ws] Note: -v/-E apply when the container is created; re-run with --recreate to apply them to %s.\n", prof.ContainerName)
	}

	// Resolve the interactive session command to run
	sessionCmd, execEnvs := runtime.ResolveSessionCommand(prof, host.XdgRuntimeDir, flagShellOnly, customCommand)
	// Exec does not inherit the container's create-time env, so x11 sessions
	// (and direct on VM hosts without Wayland) must carry DISPLAY explicitly —
	// the same value BuildRunArgs sets at creation (runtime.X11Display).
	if prof.GuiMode == "x11" || runtime.UsesX11TCP(host, prof.GuiMode) {
		execEnvs = append(execEnvs, "DISPLAY="+runtime.X11Display(host))
	}
	// Session exec attaches a TTY only when stdin is one; scripted runs
	// must work over pipes without a pty.
	execTTY := stdinIsTerminal()
	userSpec := fmt.Sprintf("%s:%s", host.UID, host.GID)
	if prof.HomeMode == "none" {
		userSpec = ""
	}

	// Validate requested sandbox support against runtime before launching
	if err := runtime.ValidateSandboxSupport(host, prof.Sandbox); err != nil {
		return err
	}

	createdNewContainer := false

	// If container is not running:
	if !st.Running {
		if flagEphemeral {
			// Ephemeral container: one-shot execution
			ctx := &runtime.RunContext{
				WorkspaceRoot: wsRoot,
				Profile:       prof,
				Host:          host,
				ImageTag:      imageTag,
				Ephemeral:     true,
				Detach:        flagDetach,
				TTY:           execTTY,
				ShellOnly:     flagShellOnly,
				CustomCommand: customCommand,
				ExtraMounts:   parsedMounts,
				ExtraEnvs:     parsedEnvs,
			}
			runArgs, err := runtime.BuildRunArgs(ctx)
			if err != nil {
				return err
			}
			if flagDryRun {
				fmt.Printf("[dry-run] %s %s\n", host.RuntimeBin, strings.Join(runArgs, " "))
				return nil
			}
			fmt.Println(ui.Dim.Render(fmt.Sprintf("[ws] Launching ephemeral %s container (%s)...", prof.OS, prof.ContainerName)))
			return handleSessionExit(wsRoot, prof.ContainerName, sessionCmd, customCommand, execTTY, runtime.RunCommand(host.RuntimeBin, runArgs...))
		}

		// Persistent container:
		if !st.Exists {
			if !flagDryRun {
				if err := ensureHomeVolumeDir(wsRoot, prof, host); err != nil {
					return err
				}
			}
			// Create new persistent container with sleep infinity keep-alive
			ctx := &runtime.RunContext{
				WorkspaceRoot: wsRoot,
				Profile:       prof,
				Host:          host,
				ImageTag:      imageTag,
				Ephemeral:     false,
				Detach:        true,
				ShellOnly:     flagShellOnly,
				ExtraMounts:   parsedMounts,
				ExtraEnvs:     parsedEnvs,
			}
			runArgs, err := runtime.BuildRunArgs(ctx)
			if err != nil {
				return err
			}
			if flagDryRun {
				execArgs := runtime.BuildExecArgs(host.RuntimeBin, host.RuntimeName, prof.ContainerName, userSpec, wsRoot, execTTY, execEnvs, sessionCmd)
				fmt.Printf("[dry-run] %s %s && %s %s\n", host.RuntimeBin, strings.Join(runArgs, " "), host.RuntimeBin, strings.Join(execArgs, " "))
				return nil
			}
			fmt.Println(ui.Dim.Render(fmt.Sprintf("[ws] Creating persistent %s container (%s)...", prof.OS, prof.ContainerName)))
			if err := runtime.RunCommand(host.RuntimeBin, runArgs...); err != nil {
				// Retry once after forcing removal of any stale container with the same name
				_ = runtime.RemoveContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName, true)
				if retryErr := runtime.RunCommand(host.RuntimeBin, runArgs...); retryErr != nil {
					return fmt.Errorf("creating container: %w", retryErr)
				}
			}
			waitForProvisioning(host.RuntimeBin, host.RuntimeName, prof.ContainerName, host.UID)
			createdNewContainer = true
		} else {
			// Existing container is stopped: start it in background
			if flagDryRun {
				execArgs := runtime.BuildExecArgs(host.RuntimeBin, host.RuntimeName, prof.ContainerName, userSpec, wsRoot, execTTY, execEnvs, sessionCmd)
				fmt.Printf("[dry-run] %s start %s && %s %s\n", host.RuntimeBin, prof.ContainerName, host.RuntimeBin, strings.Join(execArgs, " "))
				return nil
			}
			fmt.Printf("[ws] Starting existing container %s in background...\n", prof.ContainerName)
			if err := runtime.StartContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName); err != nil {
				fmt.Printf("[ws] Warning: failed to start existing container %s: %v\n", prof.ContainerName, err)
				logging.LogError(wsRoot, fmt.Sprintf("Container %s startup failure", prof.ContainerName), err, "Auto-recovering: recreating container while preserving persistent home volume")
				fmt.Printf("[ws] Container configuration is stale or references changed host devices.\n")
				fmt.Printf("[ws] Auto-recovering: recreating container %s (persistent home volume and workspace preserved)...\n", prof.ContainerName)
				_ = runtime.RemoveContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName, true)

				if err := ensureHomeVolumeDir(wsRoot, prof, host); err != nil {
					return err
				}

				// Refresh host info to detect current host devices and sockets
				if freshHost, hostErr := runtime.DetectHost(runtime.Preference(host.RuntimeName, host.RuntimeBin)); hostErr == nil {
					host = freshHost
					userSpec = fmt.Sprintf("%s:%s", host.UID, host.GID)
					if prof.HomeMode == "none" {
						userSpec = ""
					}
				}

				ctx := &runtime.RunContext{
					WorkspaceRoot: wsRoot,
					Profile:       prof,
					Host:          host,
					ImageTag:      imageTag,
					Ephemeral:     false,
					Detach:        true,
					ShellOnly:     flagShellOnly,
					ExtraMounts:   parsedMounts,
					ExtraEnvs:     parsedEnvs,
				}
				runArgs, bErr := runtime.BuildRunArgs(ctx)
				if bErr != nil {
					return bErr
				}
				fmt.Println(ui.Dim.Render(fmt.Sprintf("[ws] Creating persistent %s container (%s)...", prof.OS, prof.ContainerName)))
				if err := runtime.RunCommand(host.RuntimeBin, runArgs...); err != nil {
					logging.LogError(wsRoot, fmt.Sprintf("Recreating container %s", prof.ContainerName), err, fmt.Sprintf("Command: %s %s", host.RuntimeBin, strings.Join(runArgs, " ")))
					return fmt.Errorf("recreating container after startup failure: %w (diagnostics logged to .ws/logs/last_error.log)", err)
				}
				waitForProvisioning(host.RuntimeBin, host.RuntimeName, prof.ContainerName, host.UID)
				createdNewContainer = true
			}
		}
	}

	// Run OS and software package upgrade if --update/-u was passed or if this is a first create with update_on_create = true
	if !flagDryRun && !flagEphemeral && (flagUpdate || flagUpdateCommand != "" || (createdNewContainer && prof.UpdateOnCreate)) {
		var uCmd []string
		if flagUpdateCommand != "" {
			uCmd = config.CommandSlice(flagUpdateCommand)
		} else if len(prof.UpdateCommand) > 0 {
			uCmd = prof.UpdateCommand
		} else {
			uCmd = d.UpgradeCommand()
		}
		if len(uCmd) > 0 {
			containerUpdateRan[prof.ContainerName] = true
			fmt.Printf("[ws] Updating container OS and software packages in %s (%s)...\n", prof.ContainerName, d.Name)
			uArgs := runtime.BuildExecArgs(host.RuntimeBin, host.RuntimeName, prof.ContainerName, userSpec, wsRoot, execTTY, nil, uCmd)
			if err := runtime.RunCommand(host.RuntimeBin, uArgs...); err != nil {
				// An explicitly requested update that fails is a failure of
				// what the user asked for — never a silent warning (that hid
				// the no-new-privileges sudo breakage for months).
				return fmt.Errorf("container package update failed in %s: %w (the session was not started; run without -u to attach anyway)", prof.ContainerName, err)
			}
			fmt.Println(ui.Ok.Render(fmt.Sprintf("[ws] ✓ Container packages updated in %s.", prof.ContainerName)))
		}
	}

	// Start enabled background services and display the service status table immediately
	if !flagDryRun && !flagEphemeral {
		ensureAndPrintServices(wsRoot, prof, host)
	}

	// Record how the container was created so later runs can detect drift.
	if !flagDryRun && !flagEphemeral {
		if err := config.SaveState(wsRoot, prof.Name, config.RunState{
			ContainerName: prof.ContainerName,
			ImageTag:      imageTag,
			ImageInputs:   currentRecipe,
			ContainerHash: currentFingerprint,
			CreatedAt:     time.Now(),
		}); err != nil {
			fmt.Fprintf(os.Stderr, "[ws] Warning: could not record run state: %v\n", err)
		}
	}

	if flagDetach {
		fmt.Println(ui.Ok.Render(fmt.Sprintf("[ws] ✓ Container %s running detached.", prof.ContainerName)))
		return nil
	}

	// Attach interactive session via exec
	fmt.Println(ui.Dim.Render(fmt.Sprintf("[ws] Attaching to container %s (%s)...", prof.ContainerName, strings.Join(sessionCmd, " "))))
	execArgs := runtime.BuildExecArgs(host.RuntimeBin, host.RuntimeName, prof.ContainerName, userSpec, wsRoot, execTTY, execEnvs, sessionCmd)
	if flagDryRun {
		fmt.Printf("[dry-run] %s %s\n", host.RuntimeBin, strings.Join(execArgs, " "))
		return nil
	}
	return handleSessionExit(wsRoot, prof.ContainerName, sessionCmd, customCommand, execTTY, runtime.RunCommand(host.RuntimeBin, execArgs...))
}

// exitStatusError wraps a child process failure with an explicit message or
// silent exit-code propagation so Execute can preserve the container exit status
// without framing a normal non-zero exit as a runtime attach error.
type exitStatusError struct {
	err    error
	msg    string
	silent bool
}

func (e *exitStatusError) Error() string {
	if e.msg != "" {
		return e.msg
	}
	return e.err.Error()
}

func (e *exitStatusError) Unwrap() error {
	return e.err
}

// handleSessionExit classifies the outcome of an interactive or custom-command
// container session. Genuine runtime attach failures (launch errors or exit
// status 125) are logged to .ws/logs/last_error.log and reported as attach
// errors; interactive shell exits are treated as clean user exits; custom
// commands or non-TTY sessions propagate the child's exit code silently.
func handleSessionExit(wsRoot, containerName string, sessionCmd, customCommand []string, interactiveTTY bool, err error) error {
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	isAttachErr := !errors.As(err, &exitErr)
	var code int
	if !isAttachErr {
		code = spodExitCode(exitErr)
		isAttachErr = code == 125
	}
	if isAttachErr {
		logging.LogError(wsRoot, fmt.Sprintf("Attaching to container %s", containerName), err,
			fmt.Sprintf("Session command: %s", strings.Join(sessionCmd, " ")))
		return fmt.Errorf("attaching to container %s: %w (diagnostics logged to .ws/logs/last_error.log)", containerName, err)
	}
	if len(customCommand) > 0 && code == 127 {
		// exit 127 means command-not-found: for an explicitly requested app
		// that is "not installed in this container" — say so with the
		// package-manager fix instead of leaving a bare OCI error.
		return &exitStatusError{
			err: err,
			msg: fmt.Sprintf("%q is not installed in this container — install it first ('pacman -S <pkg>' on arch, 'apt-get install <pkg>' on ubuntu), then re-run", customCommand[0]),
		}
	}
	if len(customCommand) == 0 && interactiveTTY {
		// Interactive shells return their last command's status on bare
		// `exit` or Ctrl+D (e.g. 134 after SIGABRT, 130 after Ctrl+C).
		return nil
	}
	return &exitStatusError{err: err, silent: true}
}

// waitForProvisioning waits until the container's entrypoint has finished
// provisioning (user mapped, passwordless sudo written) before exec'ing
// update-on-create or the session. It waits for the entrypoint's
// /run/ws-provisioned marker: a getent-based wait is useless because podman
// pre-creates a passwd entry for the mapped uid (copied from the engine VM's
// user db), so getent succeeds before the entrypoint has done anything —
// that race surfaced as update-on-create hanging at a sudo password prompt.
// Images older than the marker fall through to the legacy uid check after a
// bounded wait.
func waitForProvisioning(runtimeBin, runtimeName, containerName, uid string) {
	for i := 0; i < 150; i++ { // 150 * 200ms = 30s
		if err := runtime.RuntimeCmd(runtimeBin, runtimeName, "exec", containerName, "test", "-f", "/run/ws-provisioned").Run(); err == nil {
			return
		}
		// Abort early if container exited during provisioning
		if st, _ := runtime.InspectContainer(runtimeBin, runtimeName, containerName); !st.Running {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	for i := 0; i < 50; i++ {
		cmd := runtime.RuntimeCmd(runtimeBin, runtimeName, "exec", containerName, "getent", "passwd", uid)
		if err := cmd.Run(); err == nil {
			return
		}
		// Abort early if container exited during provisioning
		if st, _ := runtime.InspectContainer(runtimeBin, runtimeName, containerName); !st.Running {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
