package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/config"
	"ws/internal/runtime"
)

// writeArgvStub writes an executable stub named `name` under dir that appends
// its argv (one invocation per line, space-joined) to dir/<name>.argv and
// exits 0. The caller must prepend dir to PATH so exec finds the stub.
func writeArgvStub(t *testing.T, dir, name string) string {
	t.Helper()
	bin := filepath.Join(dir, name)
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"" + filepath.Join(dir, name+".argv") + "\"\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("writing %s stub: %v", name, err)
	}
	return bin
}

// readStubArgv returns the recorded invocations of a writeArgvStub stub, or
// nil when the stub never ran.
func readStubArgv(t *testing.T, dir, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name+".argv"))
	if err != nil {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// writeBackupConfig seeds <wsRoot>/.ws/config.toml with a minimal config
// holding the given [backup] body.
func writeBackupConfig(t *testing.T, wsRoot, backupToml string) {
	t.Helper()
	dotWS := filepath.Join(wsRoot, ".ws")
	if err := os.MkdirAll(dotWS, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "version = \"1\"\n\n[backup]\n" + backupToml
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runBackupCmd executes `ws backup` with the given args against wsRoot,
// capturing stdout, with borg/rclone stubbed via PATH.
func runBackupCmd(t *testing.T, wsRoot string, args ...string) (string, error) {
	t.Helper()
	cmd := newBackupCommand(wsRoot)
	cmd.SetArgs(args)
	var execErr error
	out := captureStdout(t, func() {
		execErr = cmd.Execute()
	})
	return out, execErr
}

func stubBorgPathEnv(t *testing.T) string {
	t.Helper()
	stubDir := t.TempDir()
	writeArgvStub(t, stubDir, "borg")
	t.Setenv("PATH", stubDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BORG_PASSPHRASE", "test")
	t.Setenv("WS_NON_INTERACTIVE", "1")
	return stubDir
}

// A dry run against a fresh local repo must announce the skipped init and
// write absolutely nothing — no repo directory, no borg init invocation.
func TestBackupDryRunNeverWritesLocalRepo(t *testing.T) {
	wsRoot := t.TempDir()
	stubDir := stubBorgPathEnv(t)

	repo := filepath.Join(wsRoot, "fresh-repo")
	writeBackupConfig(t, wsRoot, "repo = \""+repo+"\"\n")

	out, err := runBackupCmd(t, wsRoot, "--dry-run")
	if err != nil {
		t.Fatalf("dry-run backup: %v", err)
	}
	if !strings.Contains(out, "would initialize Borg repository") {
		t.Errorf("dry run should announce the skipped init, got: %s", out)
	}
	if _, statErr := os.Stat(repo); !os.IsNotExist(statErr) {
		t.Errorf("dry run must not create the repo directory %s", repo)
	}

	calls := readStubArgv(t, stubDir, "borg")
	foundCreate := false
	for _, call := range calls {
		if strings.HasPrefix(call, "init") {
			t.Errorf("dry run must not invoke borg init: %q", call)
		}
		if strings.HasPrefix(call, "create") {
			foundCreate = true
			if !strings.Contains(call, "--dry-run") {
				t.Errorf("borg create must carry --dry-run: %q", call)
			}
			if !strings.Contains(call, repo) {
				t.Errorf("repo path must be passed verbatim: %q", call)
			}
		}
	}
	if !foundCreate {
		t.Errorf("expected a borg create invocation, got: %v", calls)
	}
}

// A live run against a fresh local repo auto-inits it and passes the repo
// path through to borg verbatim — no ssh:// transformation for local paths.
func TestBackupCreateAutoInitsLocalRepoVerbatim(t *testing.T) {
	wsRoot := t.TempDir()
	stubDir := stubBorgPathEnv(t)

	repo := filepath.Join(wsRoot, "repo")
	src := filepath.Join(wsRoot, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "file.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeBackupConfig(t, wsRoot, "repo = \""+repo+"\"\n")

	if _, err := runBackupCmd(t, wsRoot, "--source", src, "--skip-rclone"); err != nil {
		t.Fatalf("live backup: %v", err)
	}
	calls := readStubArgv(t, stubDir, "borg")
	if len(calls) < 2 || !strings.HasPrefix(calls[0], "init") {
		t.Fatalf("expected auto-init then create, got: %v", calls)
	}
	if !strings.Contains(calls[0], repo) {
		t.Errorf("init must target the repo verbatim: %q", calls[0])
	}
	if !strings.Contains(calls[1], "zstd,3") || !strings.Contains(calls[1], src) {
		t.Errorf("unexpected create invocation: %q", calls[1])
	}
	if strings.Contains(strings.Join(calls, "\n"), "ssh://") {
		t.Errorf("local repo must not be transformed into an ssh URL: %v", calls)
	}
}

// The rclone mirror source defaults to the repo itself; [backup].rclone_source
// overrides it so remote (ssh://) repos can mirror via an sftp remote.
func TestBackupRcloneMirrorSource(t *testing.T) {
	testCases := []struct {
		name         string
		rcloneSource string
	}{
		{"default mirrors the repo path", ""},
		{"rclone_source override", "piborg:/srv/borg"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wsRoot := t.TempDir()
			stubDir := stubBorgPathEnv(t)
			writeArgvStub(t, stubDir, "rclone")

			repo := filepath.Join(wsRoot, "repo")
			src := filepath.Join(wsRoot, "src")
			if err := os.MkdirAll(src, 0o755); err != nil {
				t.Fatal(err)
			}
			cfg := "repo = \"" + repo + "\"\nrclone_dest = \"gdrive:x\"\nkeep_daily = 7\n"
			if tc.rcloneSource != "" {
				cfg += "rclone_source = \"" + tc.rcloneSource + "\"\n"
			}
			writeBackupConfig(t, wsRoot, cfg)

			if _, err := runBackupCmd(t, wsRoot, "--source", src); err != nil {
				t.Fatalf("backup: %v", err)
			}
			rcCalls := readStubArgv(t, stubDir, "rclone")
			if len(rcCalls) != 1 || !strings.HasPrefix(rcCalls[0], "sync ") {
				t.Fatalf("expected exactly one rclone sync, got: %v", rcCalls)
			}
			fields := strings.Fields(rcCalls[0])
			want := tc.rcloneSource
			if want == "" {
				want = repo
			}
			if fields[1] != want {
				t.Errorf("mirror source = %q, want %q", fields[1], want)
			}
			if fields[2] != "gdrive:x" {
				t.Errorf("mirror dest = %q, want gdrive:x", fields[2])
			}
		})
	}
}

// A missing borg on the host target must fail BEFORE anything runs, naming
// both the missing binary and the fix. Without the preflight the same
// failure surfaced after the passphrase prompt as a bare "borg exited with
// status 127".
func TestBackupPreflightFailsBeforePromptWhenBorgMissing(t *testing.T) {
	wsRoot := t.TempDir()
	writeBackupConfig(t, wsRoot, "repo = \""+filepath.Join(wsRoot, "repo")+"\"\n")

	// PATH without any borg: preflight must catch it before dispatch.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("BORG_PASSPHRASE", "secret")
	t.Setenv("WS_NON_INTERACTIVE", "1")

	out, err := runBackupCmd(t, wsRoot)
	if err == nil {
		t.Fatal("expected a preflight error when borg is missing")
	}
	for _, want := range []string{"borg", "on PATH", "target \"host\"", "container"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("preflight error must contain %q, got: %v", want, err)
		}
	}
	if strings.Contains(out, "Target Borg repository") {
		t.Error("preflight must fail before the backup flow announces the repo (i.e. before the passphrase prompt)")
	}
	if _, statErr := os.Stat(filepath.Join(wsRoot, "repo")); !os.IsNotExist(statErr) {
		t.Error("preflight failure must not create the repo")
	}
}

// verify --dry-run only prints commands; a missing binary must not block the
// rehearsal.
func TestBackupVerifyDryRunSkipsPreflight(t *testing.T) {
	wsRoot := t.TempDir()
	writeBackupConfig(t, wsRoot, "repo = \""+filepath.Join(wsRoot, "repo")+"\"\n")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("BORG_PASSPHRASE", "secret")
	t.Setenv("WS_NON_INTERACTIVE", "1")

	out := captureStdout(t, func() {
		cmd := newBackupVerifyCommand(wsRoot)
		cmd.SetArgs([]string{"--dry-run", "--quick"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("verify --dry-run must not require borg on PATH: %v", err)
		}
	})
	if !strings.Contains(out, "borg") {
		t.Errorf("verify --dry-run should still print the commands, got: %s", out)
	}
}

// With borg present (stubbed), preflight is silent and the flow proceeds.
func TestBackupPreflightPassesWhenBorgPresent(t *testing.T) {
	wsRoot := t.TempDir()
	stubDir := stubBorgPathEnv(t)
	writeBackupConfig(t, wsRoot, "repo = \""+filepath.Join(wsRoot, "repo")+"\"\n")

	b, err := resolveBackupConfig(wsRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := preflightBackupTools(wsRoot, b, ""); err != nil {
		t.Fatalf("preflight must pass with a stubbed borg on PATH: %v", err)
	}
	if err := preflightBackupTools(wsRoot, b, "host"); err != nil {
		t.Fatalf("explicit host target must pass: %v", err)
	}
	if err := preflightBackupTools(wsRoot, b, "cluster"); err == nil {
		t.Error("preflight must surface an invalid target")
	}
	if calls := readStubArgv(t, stubDir, "borg"); len(calls) != 0 {
		t.Errorf("preflight must only probe, never run borg: %v", calls)
	}
}

// A repo whose parent directory is missing (unmounted backup drive) must fail
// loudly before anything is written or executed — even on a dry run.
func TestBackupFailsWhenRepoParentMissing(t *testing.T) {
	wsRoot := t.TempDir()
	stubDir := stubBorgPathEnv(t)

	parent := filepath.Join(wsRoot, "unmounted-drive")
	repo := filepath.Join(parent, "backups", "borg")
	writeBackupConfig(t, wsRoot, "repo = \""+repo+"\"\n")

	_, err := runBackupCmd(t, wsRoot, "--dry-run")
	if err == nil || !strings.Contains(err.Error(), "mounted") {
		t.Fatalf("expected an unmounted-drive error, got: %v", err)
	}
	if _, statErr := os.Stat(parent); !os.IsNotExist(statErr) {
		t.Errorf("nothing may be created under a missing repo parent: %v", statErr)
	}
	if calls := readStubArgv(t, stubDir, "borg"); len(calls) != 0 {
		t.Errorf("borg must not run when the repo parent is missing: %v", calls)
	}
}

// Sidecar argv contract: run as the host user, workspace mounted at its
// real path, HOME on the persistent gitignored cache dir, image before cmd.
func TestSidecarRunArgs(t *testing.T) {
	host := &runtime.HostInfo{UID: "501", GID: "20"}
	mounts := []string{"/ws:/ws", "/Volumes/drive/borg:/Volumes/drive/borg"}
	env := map[string]string{"BORG_REPO": "x", "BORG_PASSPHRASE": "p"}

	args := sidecarRunArgs(host, "backup-tools:latest", "/ws", "/ws/.ws/cache/borg", mounts, env, false, []string{"borg", "list", "repo"})

	joined := strings.Join(args, " ")
	for _, want := range []string{
		"run --rm",
		"-u 501:20",
		"-w /ws",
		"-v /ws:/ws",
		"-v /Volumes/drive/borg:/Volumes/drive/borg",
		"-e HOME=/ws/.ws/cache/borg",
		"-e BORG_PASSPHRASE=p",
		"backup-tools:latest borg list repo",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("argv must contain %q, got: %s", want, joined)
		}
	}
	if strings.Contains(joined, "-i ") {
		t.Error("-i must only appear when stdin is a TTY")
	}
	if idx := strings.Index(joined, "backup-tools:latest"); idx > strings.Index(joined, "borg list") {
		t.Error("image must precede the command")
	}
	ttyArgs := sidecarRunArgs(host, "img", "/ws", "/h", nil, nil, true, []string{"borg"})
	if !strings.Contains(strings.Join(ttyArgs, " "), "run --rm -i") {
		t.Errorf("TTY run must attach stdin: %v", ttyArgs)
	}
}

// The workspace always mounts; repo/rclone/ssh mounts only appear when they
// exist AND live outside the workspace; ssh repos get ~/.ssh twice (real path
// for absolute IdentityFile entries, $HOME/.ssh for ssh's default lookup).
func TestSidecarMounts(t *testing.T) {
	wsRoot := t.TempDir()
	homeDir := filepath.Join(wsRoot, ".ws", "cache", "borg")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	sshDir := filepath.Join(home, ".ssh")

	// Workspace-only when repo is inside the workspace or missing.
	inside := filepath.Join(wsRoot, "repo")
	m := sidecarMounts(wsRoot, inside, "", homeDir)
	if len(m) != 1 || m[0] != wsRoot+":"+wsRoot {
		t.Errorf("workspace-internal repo must add no mounts, got %v", m)
	}
	m = sidecarMounts(wsRoot, "/no/such/repo-xyz", "", homeDir)
	if len(m) != 1 {
		t.Errorf("missing repo must not be mounted (podman would create it root-owned): %v", m)
	}

	// An existing local repo outside the workspace mounts rw.
	outside := t.TempDir()
	m = sidecarMounts(wsRoot, outside, "", homeDir)
	if len(m) != 2 || m[1] != outside+":"+outside {
		t.Errorf("outside repo must mount rw without :ro, got %v", m)
	}

	// ssh:// repo: ssh material when present.
	m = sidecarMounts(wsRoot, "ssh://[IP_ADDRESS]/srv/backups/borg", "", homeDir)
	joined := strings.Join(m, " ")
	if _, err := os.Stat(sshDir); err == nil {
		if !strings.Contains(joined, sshDir+":"+sshDir+":ro") {
			t.Errorf("host ~/.ssh must mount at its real path ro: %v", m)
		}
		if !strings.Contains(joined, sshDir+":"+filepath.Join(homeDir, ".ssh")+":ro") {
			t.Errorf("host ~/.ssh must also mount at $HOME/.ssh: %v", m)
		}
	}
	if strings.Contains(joined, ":/") && !strings.Contains(joined, wsRoot) {
		t.Errorf("unexpected extra mount: %v", m)
	}
}

// rclone config outside the workspace mounts ro at its real path.
func TestSidecarMountsRcloneConfig(t *testing.T) {
	wsRoot := t.TempDir()
	homeDir := filepath.Join(wsRoot, ".ws", "cache", "borg")
	cfgDir := t.TempDir()
	cfg := filepath.Join(cfgDir, "rclone.conf")
	if err := os.WriteFile(cfg, []byte("[x]\ntype = s3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := sidecarMounts(wsRoot, "", cfg, homeDir)
	found := false
	for _, spec := range m {
		if spec == cfg+":"+cfg+":ro" {
			found = true
		}
	}
	if !found {
		t.Errorf("rclone config must mount ro at its real path, got %v", m)
	}
}

// The --target flag wins over [backup].target; empty means host; anything
// other than host/container/sidecar is rejected.
func TestResolveBackupTarget(t *testing.T) {
	testCases := []struct {
		name       string
		configured string
		flagValue  string
		want       string
		wantErr    bool
	}{
		{"empty means host", "", "", "host", false},
		{"config target", "container", "", "container", false},
		{"flag overrides config", "container", "host", "host", false},
		{"flag chooses container", "", "container", "container", false},
		{"sidecar from config", "sidecar", "", "sidecar", false},
		{"flag chooses sidecar", "", "sidecar", "sidecar", false},
		{"flag beats sidecar config", "sidecar", "host", "host", false},
		{"invalid config target", "cluster", "", "", true},
		{"invalid flag target", "", "remote", "", true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			b := &config.BackupConfig{Target: tc.configured}
			got, err := resolveBackupTarget(b, tc.flagValue)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got target %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("target = %q, want %q", got, tc.want)
			}
		})
	}
}

// [backup].target parses from config.toml into BackupConfig.Target.
func TestBackupConfigTargetParsing(t *testing.T) {
	wsDir := t.TempDir()
	writeBackupConfig(t, wsDir, "repo = \"/tmp/repo\"\ntarget = \"container\"\n")

	cfg, err := config.Load(filepath.Join(wsDir, ".ws", "config.toml"), wsDir)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.Backup == nil || cfg.Backup.Target != "container" {
		t.Fatalf("expected target = container, got %+v", cfg.Backup)
	}
}

// newBorgDispatcher selects the execution side: container mode carries the
// BORG_* overrides as exec env (empty values dropped, matching host-mode
// export semantics); host mode keeps the full environ-based env.
func TestNewBorgDispatcherTargetSelection(t *testing.T) {
	wsRoot := t.TempDir()
	containerCfg := &config.BackupConfig{Repo: "/tmp/repo", Target: "container", Host: "10.0.0.241"}

	d, err := newBorgDispatcher(wsRoot, containerCfg, "/tmp/repo", "secret", false, "")
	if err != nil {
		t.Fatalf("newBorgDispatcher: %v", err)
	}
	if !d.inContainer {
		t.Fatal("expected container mode from [backup].target = container")
	}
	if d.envOverrides["BORG_REPO"] != "/tmp/repo" || d.envOverrides["BORG_PASSPHRASE"] != "secret" {
		t.Errorf("expected BORG_* overrides injected, got: %v", d.envOverrides)
	}
	for k, v := range d.envOverrides {
		if v == "" {
			t.Errorf("empty override %q must be dropped, not exported", k)
		}
	}

	hostD, err := newBorgDispatcher(wsRoot, containerCfg, "/tmp/repo", "secret", false, "host")
	if err != nil {
		t.Fatalf("newBorgDispatcher host override: %v", err)
	}
	if hostD.inContainer {
		t.Error("--target host must override [backup].target = container")
	}
	if hostD.env == nil {
		t.Error("host mode must carry the environ-based env")
	}

	// Sidecar: third mode — same env semantics as container, plus the image
	// (default when unset) and the repo/rclone paths for its mounts.
	sidecarCfg := &config.BackupConfig{Repo: "/tmp/repo", Target: "sidecar"}
	sideD, err := newBorgDispatcher(wsRoot, sidecarCfg, "/tmp/repo", "secret", false, "")
	if err != nil {
		t.Fatalf("newBorgDispatcher sidecar: %v", err)
	}
	if !sideD.inSidecar || sideD.inContainer {
		t.Fatalf("expected sidecar mode, got inSidecar=%v inContainer=%v", sideD.inSidecar, sideD.inContainer)
	}
	if sideD.sidecarImage != config.DefaultBorgSidecarImage {
		t.Errorf("image default = %q, want %q", sideD.sidecarImage, config.DefaultBorgSidecarImage)
	}
	if sideD.repo != "/tmp/repo" {
		t.Errorf("repo must be recorded for sidecar mounts, got %q", sideD.repo)
	}
	if sideD.envOverrides["BORG_PASSPHRASE"] != "secret" {
		t.Error("sidecar must carry BORG_* overrides like container mode")
	}

	customCfg := &config.BackupConfig{Repo: "/tmp/repo", Image: "registry.internal/backup-tools:1.2.3"}
	customD, err := newBorgDispatcher(wsRoot, customCfg, "/tmp/repo", "secret", false, "sidecar")
	if err != nil {
		t.Fatalf("newBorgDispatcher custom image: %v", err)
	}
	if customD.sidecarImage != "registry.internal/backup-tools:1.2.3" {
		t.Errorf("[backup].image must win over the default, got %q", customD.sidecarImage)
	}
}
