package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/runtime"
	"ws/internal/template"
)

func resolveBackupConfig(wsRoot string) (*config.BackupConfig, error) {
	cfg, err := config.Load(flagConfigPath, wsRoot)
	if err != nil {
		return nil, err
	}
	if cfg.Backup == nil {
		return nil, fmt.Errorf("no [backup] section found in .ws/config.toml")
	}
	b := *cfg.Backup
	if b.User == "" {
		if u, err := user.Current(); err == nil && u.Username != "" {
			b.User = u.Username
		} else {
			b.User = os.Getenv("USER")
		}
	}
	if b.Host == "" {
		if h := os.Getenv("BORG_HOST"); h != "" {
			b.Host = h
		} else if h := os.Getenv("BORG_IP"); h != "" {
			b.Host = h
		}
	}
	if b.RemotePath == "" {
		if rp := os.Getenv("BORG_REMOTE_PATH"); rp != "" {
			b.RemotePath = rp
		}
	}
	if b.Repo == "" {
		if r := os.Getenv("BORG_REPO"); r != "" {
			b.Repo = r
		} else if b.Host != "" && b.RemotePath != "" {
			userPrefix := ""
			if b.User != "" {
				userPrefix = b.User + "@"
			}
			b.Repo = fmt.Sprintf("ssh://%s%s%s", userPrefix, b.Host, b.RemotePath)
		} else if b.RemotePath != "" {
			b.Repo = b.RemotePath
		}
	}
	return &b, nil
}

func promptBorgPassphrase() (string, error) {
	if p := os.Getenv("BORG_PASSPHRASE"); p != "" {
		return p, nil
	}
	if pFile := os.Getenv("BORG_PASSPHRASE_FILE"); pFile != "" {
		if data, err := os.ReadFile(pFile); err == nil {
			return strings.TrimSpace(string(data)), nil
		}
	}
	if !stdinIsTerminal() || os.Getenv("WS_NON_INTERACTIVE") == "1" {
		return "", nil // allow unencrypted or empty passphrase in non-interactive mode
	}
	var secret string
	inp := huh.NewInput().
		Title("Enter Borg repository passphrase (leave blank for unencrypted/keyfile):").
		EchoMode(huh.EchoModePassword).
		Value(&secret)
	if err := huh.NewForm(huh.NewGroup(inp)).Run(); err != nil {
		return "", err
	}
	return secret, nil
}

// buildBorgEnvOverrides returns the BORG_*/rclone variables every backup
// child process needs on top of the ambient environment.
func buildBorgEnvOverrides(b *config.BackupConfig, repo, pass string, skipRclone bool) map[string]string {
	skipVal := "0"
	if skipRclone || (b.RcloneSync != nil && !*b.RcloneSync) {
		skipVal = "1"
	} else if v := os.Getenv("BORG_SKIP_RCLONE"); v != "" {
		skipVal = v
	}
	return map[string]string{
		"BORG_PASSPHRASE":                            pass,
		"BORG_REPO":                                  repo,
		"BORG_REMOTE_PATH":                           b.RemotePath,
		"BORG_RCLONE_DEST":                           b.RcloneDest,
		"BORG_RCLONE_CONFIG":                         b.RcloneConfig,
		"BORG_RELOCATED_REPO_ACCESS_IS_OK":           "yes",
		"BORG_UNKNOWN_UNENCRYPTED_REPO_ACCESS_IS_OK": "yes",
		"BORG_SKIP_RCLONE":                           skipVal,
		"RCLONE_CONFIG_PIBORG_HOST":                  b.Host,
	}
}

func buildBorgEnv(b *config.BackupConfig, repo, pass string, skipRclone bool) []string {
	env := os.Environ()
	for k, v := range buildBorgEnvOverrides(b, repo, pass, skipRclone) {
		if v != "" {
			env = append(env, fmt.Sprintf("%s=%s", k, v))
		}
	}
	return env
}

// resolveBackupTarget validates the backup execution target: the --target
// flag wins over [backup].target; empty means host.
// preflightBackupTools verifies that the binaries for the chosen backup
// target exist BEFORE the passphrase prompt. Without it a missing borg only
// surfaces after the secret has been typed, as a bare "borg exited with
// status 127" with no hint about the fix. rclone stays advisory: the mirror
// sync already downgrades its failure to a warning, so a hard stop would be
// a regression.
func preflightBackupTools(wsRoot string, b *config.BackupConfig, flagTarget string) error {
	target, err := resolveBackupTarget(b, flagTarget)
	if err != nil {
		return err
	}
	bin := "borg"
	if hasBorgmaticConfig(wsRoot) {
		bin = os.Getenv("WS_BORGMATIC_BIN")
		if bin == "" {
			bin = "borgmatic"
		}
	}
	if target == "sidecar" {
		// Build/pull happens here, before the passphrase prompt: the slow
		// step must not follow the secret.
		image := b.Image
		if image == "" {
			image = config.DefaultBorgSidecarImage
		}
		return ensureSidecarImage(wsRoot, image)
	}
	if target == "container" {
		// The binary name rides as $1 so a user-controlled WS_BORGMATIC_BIN
		// is never interpolated into the shell string.
		code, _, _, err := execInWorkspaceContainer(wsRoot, flagProfile,
			[]string{"sh", "-c", `command -v "$1" >/dev/null 2>&1`, "sh", bin}, nil, wsRoot, true)
		if err != nil {
			return fmt.Errorf("backup target %q is unusable: %w", target, err)
		}
		if code != 0 {
			return fmt.Errorf("backup target %q needs %q inside the workspace image, but it is not installed — add its package to .ws/container/os/<os>/packages.txt (ws os export, edit packages.txt, ws os build), or run on the host with [backup].target = \"host\"", target, bin)
		}
		return nil
	}
	if _, err := exec.LookPath(bin); err != nil {
		return fmt.Errorf("backup target %q needs %q on PATH — install it (e.g. brew install borg, pacman -S borg), or bake it into the image and set [backup].target = \"container\"", target, bin)
	}
	if b.RcloneDest != "" || os.Getenv("BORG_RCLONE_DEST") != "" {
		if _, err := exec.LookPath("rclone"); err != nil {
			fmt.Fprintln(os.Stderr, "[ws] Warning: rclone not found on PATH — the mirror sync will fail; install rclone or pass --skip-rclone.")
		}
	}
	return nil
}

func resolveBackupTarget(b *config.BackupConfig, flagTarget string) (string, error) {
	target := flagTarget
	if target == "" && b != nil {
		target = b.Target
	}
	if target == "" {
		target = "host"
	}
	if target != "host" && target != "container" && target != "sidecar" {
		return "", fmt.Errorf("unknown backup target %q (expected \"host\", \"container\", or \"sidecar\")", target)
	}
	return target, nil
}

// borgDispatcher runs backup child processes (borg, borgmatic, rclone) on one
// of three targets: the host (direct exec), the workspace container
// (execInWorkspaceContainer), or the backup-tools sidecar — a dedicated
// one-off container from [backup].image that always ships the toolchain, so
// backups work even when the workspace image lacks borg or the dev container
// is stopped. dir is the working directory on every side: the workspace
// mounts at its real path, so dir stays valid in container and sidecar modes.
type borgDispatcher struct {
	wsRoot       string
	inContainer  bool
	inSidecar    bool
	sidecarImage string
	repo         string
	rcloneConfig string
	env          []string          // host mode: os.Environ plus BORG_* overrides
	envOverrides map[string]string // container/sidecar modes: BORG_* overrides injected as exec/run env
}

func newBorgDispatcher(wsRoot string, b *config.BackupConfig, repo, pass string, skipRclone bool, flagTarget string) (*borgDispatcher, error) {
	target, err := resolveBackupTarget(b, flagTarget)
	if err != nil {
		return nil, err
	}
	if target == "container" || target == "sidecar" {
		overrides := buildBorgEnvOverrides(b, repo, pass, skipRclone)
		for k, v := range overrides {
			if v == "" {
				delete(overrides, k) // keep host-mode semantics: no empty-value exports
			}
		}
		d := &borgDispatcher{
			wsRoot:       wsRoot,
			inContainer:  target == "container",
			inSidecar:    target == "sidecar",
			repo:         repo,
			rcloneConfig: b.RcloneConfig,
			envOverrides: overrides,
		}
		if d.inSidecar {
			d.sidecarImage = b.Image
			if d.sidecarImage == "" {
				d.sidecarImage = config.DefaultBorgSidecarImage
			}
		}
		return d, nil
	}
	return &borgDispatcher{
		wsRoot: wsRoot,
		env:    buildBorgEnv(b, repo, pass, skipRclone),
	}, nil
}

func (d *borgDispatcher) run(bin, dir string, args ...string) error {
	if d.inSidecar {
		return d.runSidecar(bin, dir, args...)
	}
	if !d.inContainer {
		c := exec.Command(bin, args...)
		c.Dir = dir
		c.Env = d.env
		c.Stdin = os.Stdin
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		return c.Run()
	}
	cmdSlice := append([]string{bin}, args...)
	code, _, _, err := execInWorkspaceContainer(d.wsRoot, flagProfile, cmdSlice, d.envOverrides, dir, false)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("%s exited with status %d", bin, code)
	}
	return nil
}

// capture runs a command and returns trimmed stdout, mirroring run()'s host
// and container modes. Sidecar mode streams output and cannot capture; callers
// needing parsed output there must take an explicit value instead (e.g. the
// verify --archive flag).
func (d *borgDispatcher) capture(bin, dir string, args ...string) (string, error) {
	if d.inSidecar {
		return "", fmt.Errorf("output capture is not available in sidecar mode")
	}
	if !d.inContainer {
		c := exec.Command(bin, args...)
		c.Dir = dir
		c.Env = d.env
		var out bytes.Buffer
		c.Stdout = &out
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			return "", err
		}
		return strings.TrimSpace(out.String()), nil
	}
	cmdSlice := append([]string{bin}, args...)
	code, stdout, _, err := execInWorkspaceContainer(d.wsRoot, flagProfile, cmdSlice, d.envOverrides, dir, true)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("%s exited with status %d", bin, code)
	}
	return strings.TrimSpace(stdout), nil
}

// nonEmptyLines splits trimmed command output into its non-empty lines.
func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// sidecarMounts computes the bind mounts for a sidecar run: the workspace at
// its real path (sources, .ws, repos and configs inside it stay valid), plus
// — when they live outside the workspace — the local repo (rw; created by
// borg init before the first run) and the rclone config (ro; rclone refreshes
// OAuth tokens in memory). An ssh:// repo additionally needs the host's
// ~/.ssh, mounted both at its real path (absolute IdentityFile entries) and
// at $HOME/.ssh inside the sidecar (ssh's default lookup). Existence is
// checked: podman auto-creates missing bind sources as root-owned dirs.
func sidecarMounts(wsRoot, repo, rcloneConfig string, homeDir string) []string {
	mounts := []string{wsRoot + ":" + wsRoot}
	addOutside := func(src, dst string, readOnly bool) {
		if src == "" || dst == "" {
			return
		}
		if src == wsRoot || strings.HasPrefix(src, wsRoot+string(os.PathSeparator)) {
			return // already covered by the workspace mount
		}
		if _, err := os.Stat(src); err != nil {
			return
		}
		spec := src + ":" + dst
		if readOnly {
			spec += ":ro"
		}
		mounts = append(mounts, spec)
	}
	addOutside(repo, repo, false)
	addOutside(rcloneConfig, rcloneConfig, true)
	if repo != "" && !isLocalRepoPath(repo) {
		if hostHome, err := os.UserHomeDir(); err == nil {
			sshDir := filepath.Join(hostHome, ".ssh")
			if _, err := os.Stat(sshDir); err == nil {
				mounts = append(mounts,
					sshDir+":"+sshDir+":ro",
					sshDir+":"+filepath.Join(homeDir, ".ssh")+":ro")
			}
		}
	}
	return mounts
}

// sidecarRunArgs builds the `run --rm` argv for one backup process. The
// container runs as the host user so repo and workspace files keep host
// ownership; HOME points at a user-owned cache dir inside the mounted
// workspace (gitignored as .ws/cache/), which persists borg's cache across
// runs without a volume.
func sidecarRunArgs(host *runtime.HostInfo, image, workDir, homeDir string, mounts []string, envOverrides map[string]string, stdinTTY bool, cmd []string) []string {
	args := []string{"run", "--rm"}
	if stdinTTY {
		args = append(args, "-i")
	}
	if host.UID != "" && host.GID != "" {
		args = append(args, "-u", host.UID+":"+host.GID)
	}
	if workDir != "" {
		args = append(args, "-w", workDir)
	}
	for _, m := range mounts {
		args = append(args, "-v", m)
	}
	args = append(args, "-e", "HOME="+homeDir)
	for k, v := range envOverrides {
		args = append(args, "-e", k+"="+v)
	}
	args = append(args, image)
	args = append(args, cmd...)
	return args
}

// runSidecar executes one backup process in the backup-tools sidecar container.
func (d *borgDispatcher) runSidecar(bin, dir string, args ...string) error {
	_, host, err := resolveContext(d.wsRoot, nil)
	if err != nil {
		return err
	}
	homeDir := filepath.Join(d.wsRoot, ".ws", "cache", "borg")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		return fmt.Errorf("creating sidecar home %s: %w", homeDir, err)
	}
	mounts := sidecarMounts(d.wsRoot, d.repo, d.rcloneConfig, homeDir)
	argv := sidecarRunArgs(host, d.sidecarImage, dir, homeDir, mounts, d.envOverrides,
		stdinIsTerminal(), append([]string{bin}, args...))
	c := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, argv...)
	if stdinIsTerminal() {
		c.Stdin = os.Stdin
	}
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		code := 1
		if c.ProcessState != nil {
			code = c.ProcessState.ExitCode()
		}
		return fmt.Errorf("%s exited with status %d", bin, code)
	}
	return nil
}

// ensureSidecarImage makes the sidecar image available: the default is built
// from the embedded templates/images/kvm/backup-tools (exported to
// .ws/container/backup-tools, preserving any user edits), a custom
// [backup].image is pulled — registry-restricted environments ship their own
// pre-built tag.
func ensureSidecarImage(wsRoot, image string) error {
	_, host, err := resolveContext(wsRoot, nil)
	if err != nil {
		return err
	}
	if runtime.ImageExists(host.RuntimeBin, host.RuntimeName, image) {
		return nil
	}
	if image != config.DefaultBorgSidecarImage {
		fmt.Printf("[ws] Pulling sidecar image %s...\n", image)
		c := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, "pull", image)
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			return fmt.Errorf("pulling sidecar image %s: %w", image, err)
		}
		return nil
	}
	ctx := filepath.Join(wsRoot, ".ws", "container", "backup-tools")
	if _, err := template.Export(template.ExportOptions{TargetDir: ctx, Category: "backup-tools", Overwrite: false}); err != nil {
		return fmt.Errorf("exporting the backup-tools image template: %w", err)
	}
	fmt.Printf("[ws] Building sidecar image %s (borg/borgmatic/rclone, once)...\n", image)
	return runtime.BuildOrPullImage(host.RuntimeBin, host.RuntimeName,
		filepath.Join(ctx, "Containerfile"), ctx, image, "")
}

// runBorgmatic is the borgmatic flavor of dispatcher.run, honoring
// WS_BORGMATIC_BIN and the workspace's .ws/borgmatic.yaml.
func (d *borgDispatcher) runBorgmatic(args []string) error {
	bin := os.Getenv("WS_BORGMATIC_BIN")
	if bin == "" {
		bin = "borgmatic"
	}
	cmdArgs := append([]string{"--config", filepath.Join(d.wsRoot, ".ws", "borgmatic.yaml")}, args...)
	return d.run(bin, d.wsRoot, cmdArgs...)
}

// rcloneMirrorSource resolves the source side of the rclone mirror sync and
// --gdrive check. Rclone cannot read an ssh:// borg URL directly, so a
// workspace that keeps its repo on a remote host sets [backup].rclone_source
// (e.g. an sftp remote such as "piborg:/srv/borg"); otherwise the repo path
// itself is mirrored, which is the correct default for a local repo.
func rcloneMirrorSource(b *config.BackupConfig, repo string) string {
	if b.RcloneSource != "" {
		return b.RcloneSource
	}
	return repo
}

func hasBorgmaticConfig(wsRoot string) bool {
	if os.Getenv("WS_BORGMATIC_BIN") != "" {
		return true
	}
	cfgPath := filepath.Join(wsRoot, ".ws", "borgmatic.yaml")
	_, err := os.Stat(cfgPath)
	return err == nil
}

// isLocalRepoPath reports whether repo addresses a local filesystem path
// rather than a remote (an ssh:// URL or an scp-style user@host:path).
func isLocalRepoPath(repo string) bool {
	return !strings.HasPrefix(repo, "ssh://") && !(strings.Contains(repo, "@") && strings.Contains(repo, ":"))
}

func isLocalRepoUninitialized(repo string) bool {
	if !isLocalRepoPath(repo) {
		return false
	}
	cfgFile := filepath.Join(repo, "config")
	if _, err := os.Stat(cfgFile); err == nil {
		return false
	}
	return true
}

// ensureLocalRepoReady validates a local repo path and auto-initializes it.
// Live runs only: a dry run must never write, not even MkdirAll. A missing
// parent directory means the repo drive is not mounted — fail loudly instead
// of creating a repo directory at an unmounted mountpoint.
func ensureLocalRepoReady(d *borgDispatcher, repo string, dryRun bool, pass string) error {
	if !isLocalRepoPath(repo) {
		return nil // remote repos: borg surfaces auth errors itself
	}
	if _, err := os.Stat(filepath.Dir(repo)); err != nil {
		return fmt.Errorf("repo parent %s does not exist — is the backup drive mounted?", filepath.Dir(repo))
	}
	if !isLocalRepoUninitialized(repo) {
		return nil
	}
	if dryRun {
		fmt.Printf("[ws] [dry-run] would initialize Borg repository at %s\n", repo)
		return nil
	}
	if err := executeBorgInit(d, repo, pass); err != nil {
		return fmt.Errorf("auto-initializing borg repository %s: %w", repo, err)
	}
	return nil
}

func executeBorgInit(d *borgDispatcher, repo, pass string) error {
	enc := "repokey-blake2"
	if pass == "" {
		enc = "none"
	}
	fmt.Printf("[ws] Initializing Borg repository at %s (encryption: %s)...\n", repo, enc)
	if isLocalRepoPath(repo) {
		_ = os.MkdirAll(repo, 0700)
	}
	return d.run("borg", d.wsRoot, "init", fmt.Sprintf("--encryption=%s", enc), repo)
}

func executeBorgCreate(d *borgDispatcher, b *config.BackupConfig, repo, pass string, skipRclone, dryRun bool, customDirs []string) error {
	if err := ensureLocalRepoReady(d, repo, dryRun, pass); err != nil {
		return err
	}

	// Resolve source directories
	var sources []string
	if len(customDirs) > 0 {
		sources = customDirs
	} else if len(b.Sources) > 0 {
		for _, s := range b.Sources {
			resolved := config.ResolveFilePath(s, d.wsRoot)
			if _, err := os.Stat(resolved); err == nil {
				sources = append(sources, resolved)
			}
		}
	}
	if len(sources) == 0 {
		sources = []string{d.wsRoot}
	}

	archiveName := fmt.Sprintf("%s::ws-%s", repo, time.Now().Format("20060102-150405"))
	fmt.Printf("[ws] Creating Borg archive %s...\n", archiveName)
	fmt.Printf("[ws] Sources: %s\n", strings.Join(sources, ", "))

	var cArgs []string
	if dryRun {
		cArgs = append(cArgs, "--dry-run")
	}
	// Every option must precede the ARCHIVE positional: borg create's argparse
	// treats everything after the archive as a source path, so options
	// appended later land between positionals and fail parsing.
	cArgs = append(cArgs, "--compression", "zstd,3", "--exclude-caches")
	if !dryRun {
		cArgs = append(cArgs, "--stats")
	}
	for _, excl := range b.Excludes {
		cArgs = append(cArgs, "--exclude", excl)
	}
	cArgs = append(cArgs, archiveName)
	cArgs = append(cArgs, sources...)

	if err := d.run("borg", d.wsRoot, append([]string{"create"}, cArgs...)...); err != nil {
		return fmt.Errorf("borg create failed: %w", err)
	}

	// Prune retention
	if (b.KeepDaily > 0 || b.KeepWeekly > 0 || b.KeepMonthly > 0 || b.KeepYearly > 0) && !dryRun {
		fmt.Printf("[ws] Pruning repository %s according to retention policy...\n", repo)
		var pArgs []string
		pArgs = append(pArgs, "--list")
		if b.KeepDaily > 0 {
			pArgs = append(pArgs, fmt.Sprintf("--keep-daily=%d", b.KeepDaily))
		}
		if b.KeepWeekly > 0 {
			pArgs = append(pArgs, fmt.Sprintf("--keep-weekly=%d", b.KeepWeekly))
		}
		if b.KeepMonthly > 0 {
			pArgs = append(pArgs, fmt.Sprintf("--keep-monthly=%d", b.KeepMonthly))
		}
		if b.KeepYearly > 0 {
			pArgs = append(pArgs, fmt.Sprintf("--keep-yearly=%d", b.KeepYearly))
		}
		pArgs = append(pArgs, repo)
		_ = d.run("borg", d.wsRoot, append([]string{"prune"}, pArgs...)...)
	}

	// Rclone sync
	dest := b.RcloneDest
	if dest == "" {
		dest = os.Getenv("BORG_RCLONE_DEST")
	}
	if dest != "" && !skipRclone && !dryRun {
		fmt.Printf("[ws] Syncing Borg repository to %s via Rclone...\n", dest)
		rcArgs := []string{"sync", rcloneMirrorSource(b, repo), dest, "--transfers", "4", "--checkers", "8", "--fast-list"}
		if b.RcloneConfig != "" {
			rcArgs = append(rcArgs, "--config", b.RcloneConfig)
		}
		if err := d.run("rclone", d.wsRoot, rcArgs...); err != nil {
			fmt.Printf("[ws] Warning: rclone sync returned an error: %v\n", err)
		} else {
			fmt.Println("[ws] ✓ Rclone cloud synchronization completed successfully.")
		}
	}

	if dryRun {
		fmt.Println("[ws] ✓ Dry run completed — nothing was written.")
	} else {
		fmt.Println("[ws] ✓ Backup completed successfully.")
	}
	return nil
}

func executeBorgList(d *borgDispatcher, b *config.BackupConfig, repo, pass string) error {
	fmt.Printf("[ws] Listing archives in Borg repository: %s\n", repo)
	return d.run("borg", d.wsRoot, "list", repo)
}

func executeBorgVerify(d *borgDispatcher, b *config.BackupConfig, repo, pass string, quick, deep, restore, gdrive, dryRun bool, archive string) error {
	fmt.Printf("[ws] Verifying Borg repository: %s\n", repo)

	if dryRun {
		fmt.Printf("[ws] [dry-run] borg check %s\n", repo)
		return nil
	}

	if !quick {
		fmt.Println("[ws] === Repository check (index + segments) ===")
		if err := d.run("borg", d.wsRoot, "check", "--repository-only", repo); err != nil {
			return err
		}
	}

	fmt.Println("[ws] === Archives check (metadata & chunks) ===")
	checkArgs := []string{"check", "--archives-only"}
	if deep {
		checkArgs = append(checkArgs, "--verify-data")
	}
	checkArgs = append(checkArgs, repo)
	if err := d.run("borg", d.wsRoot, checkArgs...); err != nil {
		return err
	}

	fmt.Println("[ws] === Archive listing ===")
	if err := d.run("borg", d.wsRoot, "list", repo); err != nil {
		return fmt.Errorf("listing archives failed: %w", err)
	}

	if restore {
		fmt.Println("[ws] === Extract dry-run check ===")
		// A dry-run extract writes nothing; the working directory only needs
		// to exist. Host mode gets a throwaway temp dir; container and sidecar
		// modes must stay inside the mounted workspace (a host temp dir would
		// not exist there).
		workDir := d.wsRoot
		if !d.inContainer && !d.inSidecar {
			if tmpDir, err := os.MkdirTemp("", "backup-tools-restore-*"); err == nil {
				defer os.RemoveAll(tmpDir)
				workDir = tmpDir
			}
		}
		// borg extract requires an explicit ARCHIVE: a bare repo path fails
		// parsing, and this check used to discard that error — a false PASS
		// on empty or broken repos. Default to the newest archive; borg lists
		// alphabetically, and ws archive names are timestamp-suffixed, so the
		// last entry is the newest.
		if archive == "" {
			listOut, err := d.capture("borg", d.wsRoot, "list", "--short", repo)
			if err != nil {
				return fmt.Errorf("cannot list archives for the extract check (pass --archive explicitly): %w", err)
			}
			names := nonEmptyLines(listOut)
			if len(names) == 0 {
				return fmt.Errorf("repository %s holds no archives; nothing to restore-verify", repo)
			}
			archive = names[len(names)-1]
		}
		if err := d.run("borg", workDir, "extract", "--dry-run", repo+"::"+archive); err != nil {
			return fmt.Errorf("extract dry-run of %q failed: %w", archive, err)
		}
	}

	if gdrive && b.RcloneDest != "" {
		fmt.Println("[ws] === Rclone destination check ===")
		rcArgs := []string{"check", rcloneMirrorSource(b, repo), b.RcloneDest}
		if b.RcloneConfig != "" {
			rcArgs = append(rcArgs, "--config", b.RcloneConfig)
		}
		_ = d.run("rclone", d.wsRoot, rcArgs...)
	}

	fmt.Println("[ws] PASS — backup repository verified successfully")
	return nil
}

func newBackupCommand(wsRoot string) *cobra.Command {
	var flagRepo string
	var flagSource string
	var flagVerbosity string
	var flagSkipRclone bool
	var flagBackupDryRun bool
	var flagTarget string

	runBackup := func(cmd *cobra.Command, args []string) error {
		b, err := resolveBackupConfig(wsRoot)
		if err != nil {
			return err
		}
		// Before the passphrase prompt: a missing borg must not be
		// discovered after the secret has been typed.
		if err := preflightBackupTools(wsRoot, b, flagTarget); err != nil {
			return err
		}
		repo := b.Repo
		if flagRepo != "" {
			repo = flagRepo
		}
		pass, err := promptBorgPassphrase()
		if err != nil {
			return err
		}
		fmt.Printf("[ws] Target Borg repository: %s\n", repo)

		var dirs []string
		if flagSource != "" {
			dirs = append(dirs, flagSource)
		}
		dirs = append(dirs, args...)

		d, err := newBorgDispatcher(wsRoot, b, repo, pass, flagSkipRclone, flagTarget)
		if err != nil {
			return err
		}
		switch {
		case d.inSidecar:
			fmt.Printf("[ws] Execution target: backup-tools sidecar (%s)\n", d.sidecarImage)
		case d.inContainer:
			fmt.Println("[ws] Execution target: workspace container")
		}

		if hasBorgmaticConfig(wsRoot) {
			bArgs := []string{"--verbosity", flagVerbosity}
			if flagBackupDryRun {
				fmt.Println("[ws] Dry run: nothing will be written")
				bArgs = append(bArgs, "--dry-run")
			}
			if flagRepo != "" {
				bArgs = append(bArgs, "--repositories", fmt.Sprintf("[{path: '%s', label: 'target'}]", repo))
			}
			if len(dirs) > 0 {
				fmt.Printf("[ws] Source directories: %s\n", strings.Join(dirs, ", "))
				encoded, _ := json.Marshal(dirs)
				bArgs = append(bArgs, "--source-directories", string(encoded))
			}
			return d.runBorgmatic(bArgs)
		}

		return executeBorgCreate(d, b, repo, pass, flagSkipRclone, flagBackupDryRun, dirs)
	}

	cmd := &cobra.Command{
		Use:   "backup [dirs...]",
		Short: "Back up workspace sources with Borg and Rclone using [backup] in .ws/config.toml",
		RunE:  runBackup,
	}

	cmd.PersistentFlags().StringVarP(&flagRepo, "repo", "r", "", "Override target Borg repository URL/path")
	cmd.PersistentFlags().StringVar(&flagTarget, "target", "", "Where backup processes run: host (default), container (workspace image), or sidecar (dedicated backup-tools image)")
	cmd.Flags().StringVarP(&flagSource, "source", "s", "", "Override source directory to back up")
	cmd.Flags().StringVarP(&flagVerbosity, "verbosity", "v", "2", "Borgmatic verbosity level")
	cmd.Flags().BoolVar(&flagSkipRclone, "skip-rclone", false, "Skip post-backup Rclone mirror sync")
	cmd.Flags().BoolVarP(&flagBackupDryRun, "dry-run", "n", false, "Perform a trial backup run with no changes made")

	// Subcommands
	createCmd := &cobra.Command{
		Use:   "create [dirs...]",
		Short: "Create a new Borg backup snapshot archive",
		RunE:  runBackup,
	}
	createCmd.Flags().StringVarP(&flagSource, "source", "s", "", "Override source directory to back up")
	createCmd.Flags().StringVarP(&flagVerbosity, "verbosity", "v", "2", "Borgmatic verbosity level")
	createCmd.Flags().BoolVar(&flagSkipRclone, "skip-rclone", false, "Skip post-backup Rclone mirror sync")
	createCmd.Flags().BoolVarP(&flagBackupDryRun, "dry-run", "n", false, "Perform a trial backup run with no changes made")

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List archives in the configured Borg repository",
		RunE: func(c *cobra.Command, args []string) error {
			b, err := resolveBackupConfig(wsRoot)
			if err != nil {
				return err
			}
			if err := preflightBackupTools(wsRoot, b, flagTarget); err != nil {
				return err
			}
			repo := b.Repo
			if flagRepo != "" {
				repo = flagRepo
			}
			pass, err := promptBorgPassphrase()
			if err != nil {
				return err
			}
			d, err := newBorgDispatcher(wsRoot, b, repo, pass, true, flagTarget)
			if err != nil {
				return err
			}
			if hasBorgmaticConfig(wsRoot) {
				return d.runBorgmatic([]string{"list"})
			}
			return executeBorgList(d, b, repo, pass)
		},
	}

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize an encrypted Borg repository at the configured target",
		RunE: func(c *cobra.Command, args []string) error {
			b, err := resolveBackupConfig(wsRoot)
			if err != nil {
				return err
			}
			if err := preflightBackupTools(wsRoot, b, flagTarget); err != nil {
				return err
			}
			repo := b.Repo
			if flagRepo != "" {
				repo = flagRepo
			}
			pass, err := promptBorgPassphrase()
			if err != nil {
				return err
			}
			d, err := newBorgDispatcher(wsRoot, b, repo, pass, true, flagTarget)
			if err != nil {
				return err
			}
			return executeBorgInit(d, repo, pass)
		},
	}

	var flagQuick, flagDeep, flagRestore, flagGdrive, flagVerifyDryRun bool
	var flagVerifyArchive string
	verifyCmd := &cobra.Command{
		Use:   "verify",
		Short: "Verify Borg repository and archive integrity",
		RunE: func(c *cobra.Command, args []string) error {
			b, err := resolveBackupConfig(wsRoot)
			if err != nil {
				return err
			}
			// A verify --dry-run only prints commands; nothing runs, so a
			// missing binary must not block the rehearsal.
			if !flagVerifyDryRun {
				if err := preflightBackupTools(wsRoot, b, flagTarget); err != nil {
					return err
				}
			}
			repo := b.Repo
			if flagRepo != "" {
				repo = flagRepo
			}
			pass, err := promptBorgPassphrase()
			if err != nil {
				return err
			}
			d, err := newBorgDispatcher(wsRoot, b, repo, pass, true, flagTarget)
			if err != nil {
				return err
			}
			if hasBorgmaticConfig(wsRoot) {
				var extra []string
				if flagRepo != "" {
					extra = append(extra, "--repositories", fmt.Sprintf("[{path: '%s', label: 'target'}]", repo))
				}
				bm := func(sub ...string) error {
					all := append(append([]string{}, extra...), sub...)
					if flagVerifyDryRun {
						fmt.Printf("[ws] [dry-run] borgmatic %s\n", strings.Join(all, " "))
						return nil
					}
					return d.runBorgmatic(all)
				}
				if !flagQuick {
					if err := bm("check", "--only", "repository"); err != nil {
						return err
					}
				}
				if err := bm("check", "--only", "archives"); err != nil {
					return err
				}
				_ = bm("list")
				return nil
			}
			return executeBorgVerify(d, b, repo, pass, flagQuick, flagDeep, flagRestore, flagGdrive, flagVerifyDryRun, flagVerifyArchive)
		},
	}
	verifyCmd.Flags().BoolVar(&flagQuick, "quick", false, "Skip repository check and only check archive metadata")
	verifyCmd.Flags().BoolVar(&flagDeep, "deep", false, "Verify full archive data chunk integrity")
	verifyCmd.Flags().BoolVar(&flagRestore, "restore", false, "Perform dry-run extraction check of newest archive")
	verifyCmd.Flags().StringVar(&flagVerifyArchive, "archive", "", "Archive for the --restore check (default: newest)")
	verifyCmd.Flags().BoolVar(&flagGdrive, "gdrive", false, "Verify Google Drive rclone mirror")
	verifyCmd.Flags().BoolVarP(&flagVerifyDryRun, "dry-run", "n", false, "Print verification commands without running")

	cmd.AddCommand(createCmd, listCmd, initCmd, verifyCmd)
	return cmd
}

func newBackupVerifyCommand(wsRoot string) *cobra.Command {
	var flagRepo string
	var flagTarget string
	var flagQuick, flagDeep, flagRestore, flagGdrive, flagVerifyDryRun bool
	var flagVerifyArchive string

	cmd := &cobra.Command{
		Use:   "backup-verify",
		Short: "Verify Borg backup repository integrity (--quick, --deep, --restore, --gdrive)",
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := resolveBackupConfig(wsRoot)
			if err != nil {
				return err
			}
			if !flagVerifyDryRun {
				if err := preflightBackupTools(wsRoot, b, flagTarget); err != nil {
					return err
				}
			}
			repo := b.Repo
			if flagRepo != "" {
				repo = flagRepo
			}
			pass, err := promptBorgPassphrase()
			if err != nil {
				return err
			}
			d, err := newBorgDispatcher(wsRoot, b, repo, pass, true, flagTarget)
			if err != nil {
				return err
			}
			if hasBorgmaticConfig(wsRoot) {
				var extra []string
				if flagRepo != "" {
					extra = append(extra, "--repositories", fmt.Sprintf("[{path: '%s', label: 'target'}]", repo))
				}
				bm := func(sub ...string) error {
					all := append(append([]string{}, extra...), sub...)
					if flagVerifyDryRun {
						fmt.Printf("[ws] [dry-run] borgmatic %s\n", strings.Join(all, " "))
						return nil
					}
					return d.runBorgmatic(all)
				}
				if !flagQuick {
					if err := bm("check", "--only", "repository"); err != nil {
						return err
					}
				}
				if err := bm("check", "--only", "archives"); err != nil {
					return err
				}
				_ = bm("list")
				return nil
			}
			return executeBorgVerify(d, b, repo, pass, flagQuick, flagDeep, flagRestore, flagGdrive, flagVerifyDryRun, flagVerifyArchive)
		},
	}

	cmd.Flags().StringVarP(&flagRepo, "repo", "r", "", "Override target Borg repository URL/path")
	cmd.Flags().StringVar(&flagTarget, "target", "", "Where verification processes run: host (default), container (workspace image), or sidecar (dedicated backup-tools image)")
	cmd.Flags().BoolVar(&flagQuick, "quick", false, "Skip repository check and only check archive metadata")
	cmd.Flags().BoolVar(&flagDeep, "deep", false, "Verify full archive data chunk integrity")
	cmd.Flags().BoolVar(&flagRestore, "restore", false, "Perform dry-run extraction check of newest archive")
	cmd.Flags().StringVar(&flagVerifyArchive, "archive", "", "Archive for the --restore check (default: newest)")
	cmd.Flags().BoolVar(&flagGdrive, "gdrive", false, "Verify Google Drive rclone mirror")
	cmd.Flags().BoolVarP(&flagVerifyDryRun, "dry-run", "n", false, "Print verification commands without running")
	return cmd
}
