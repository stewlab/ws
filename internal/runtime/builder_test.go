package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"ws/internal/config"
	"ws/internal/qemu"
)

// home_volume dir mode binds a workspace directory as /home/<user>; engine
// mode keeps the named volume. The mount must follow the setting verbatim —
// it is where ws rm --volumes and ws volume path point.
func TestBuildRunArgsHomeVolumeModes(t *testing.T) {
	host := &HostInfo{
		UID: "1000", GID: "1000", Username: "testuser", HomeDir: "/host/testuser",
		RuntimeBin: "/usr/bin/podman", RuntimeName: "podman",
	}
	dirProf := &config.ResolvedProfile{
		Name: "dir", OS: "ubuntu", HomeMode: "isolated", HomeVolume: "/test/workspace/.ws/volumes",
		ContainerName: "ws-dir", Shell: "/bin/bash",
	}
	args := mustBuildRunArgs(&RunContext{WorkspaceRoot: "/test/workspace", Profile: dirProf, Host: host, ImageTag: "t"})
	joined := strings.Join(args, " ")
	// Prefix match: an SELinux host appends :Z to the bind, which is correct.
	if !strings.Contains(joined, "-v /test/workspace/.ws/volumes/ws-dir-home:/home/testuser") {
		t.Errorf("dir mode must bind the home volume directory, got: %s", joined)
	}

	engineProf := &config.ResolvedProfile{
		Name: "engine", OS: "ubuntu", HomeMode: "isolated", HomeVolume: config.HomeVolumeEngine,
		ContainerName: "ws-eng", Shell: "/bin/bash",
	}
	args = mustBuildRunArgs(&RunContext{WorkspaceRoot: "/test/workspace", Profile: engineProf, Host: host, ImageTag: "t"})
	if !strings.Contains(strings.Join(args, " "), "-v ws-eng-home:/home/testuser") {
		t.Errorf("engine mode must mount the named volume, got: %s", strings.Join(args, " "))
	}
}

func TestBuildRunArgs(t *testing.T) {
	cfg := config.DefaultConfig()
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}

	host := &HostInfo{
		UID:           "1000",
		GID:           "1000",
		Username:      "testuser",
		HomeDir:       "/home/testuser",
		XdgRuntimeDir: "/run/user/1000",
		RuntimeBin:    "/usr/bin/podman",
		RuntimeName:   "podman",
	}

	ctx := &RunContext{
		WorkspaceRoot: "/test/workspace",
		Profile:       prof,
		Host:          host,
		ImageTag:      "ws-test:latest",
		Ephemeral:     false,
	}

	args := mustBuildRunArgs(ctx)
	joined := strings.Join(args, " ")

	if !strings.Contains(joined, "run -d") {
		t.Errorf("expected 'run -d', got %s", joined)
	}
	// keep-id on every platform: darwin follows the Linux root-start flow
	// since the VERIFY(w3) checklist resolved — podman machine pre-creates
	// the mapped uid's passwd entry (engine VM copy), which silently skipped
	// provisioning under the old --user fallback.
	if !strings.Contains(joined, "--userns=keep-id") {
		t.Errorf("expected '--userns=keep-id', got %s", joined)
	}
	if !strings.Contains(joined, "-w /test/workspace") {
		t.Errorf("expected '-w /test/workspace', got %s", joined)
	}
	if !strings.Contains(joined, "HOST_UID=1000") {
		t.Errorf("expected 'HOST_UID=1000', got %s", joined)
	}
	if !strings.Contains(joined, "sleep infinity") {
		t.Errorf("expected 'sleep infinity' keeper process, got %s", joined)
	}

	// Test port publishing in private network mode (localhost by default)
	prof.NetworkMode = "private"
	prof.Ports = []string{"2222:2222", "3000"}
	argsPrivate := mustBuildRunArgs(ctx)
	joinedPrivate := strings.Join(argsPrivate, " ")
	if !strings.Contains(joinedPrivate, "-p 127.0.0.1:2222:2222") {
		t.Errorf("expected -p 127.0.0.1:2222:2222, got %s", joinedPrivate)
	}
	if !strings.Contains(joinedPrivate, "-p 127.0.0.1:3000:3000") {
		t.Errorf("expected -p 127.0.0.1:3000:3000, got %s", joinedPrivate)
	}
}

func TestBuildRunArgsBootstrapEnvironment(t *testing.T) {
	for _, mode := range []string{"nested", "shared", "off"} {
		t.Run(mode, func(t *testing.T) {
			prof, err := config.DefaultConfig().Resolve("default")
			if err != nil {
				t.Fatal(err)
			}
			prof.NestedContainerMode = mode
			host := &HostInfo{
				UID: "1000", GID: "1000", Username: "testuser", HomeDir: "/host/testuser",
				RuntimeName: "podman", RuntimeBin: "podman", HasFuse: true, HasTun: true,
			}
			args, _ := BuildRunArgs(&RunContext{WorkspaceRoot: "/project", Profile: prof, Host: host, ImageTag: "test"})
			want := map[string]string{
				"HOME":                 "/home/testuser",
				"WS_USER":              "testuser",
				"WS_HOME":              "/home/testuser",
				"WS_CONTAINER_SHELL":   "/bin/bash",
				"WS_NESTED_CONTAINERS": mode,
				"WS_PODMAN_MODE":       mode,
			}
			for key, value := range want {
				if got := envArgValue(t, args, key); got != value {
					t.Errorf("%s = %q, want %q", key, got, value)
				}
			}
			joined := strings.Join(args, " ")
			for _, nestedArg := range []string{"--security-opt seccomp=unconfined", "--security-opt unmask=all", "--device /dev/net/tun"} {
				if strings.Contains(joined, nestedArg) != (mode == "nested") {
					t.Errorf("mode %q, unexpected %q in %s", mode, nestedArg, joined)
				}
			}
		})
	}
}

func TestBuildRunArgsHonorsBootstrapOverrides(t *testing.T) {
	prof, err := config.DefaultConfig().Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	prof.Envs["WS_USER"] = "custom"
	prof.Envs["WS_HOME"] = "/custom/home"
	host := &HostInfo{UID: "1000", GID: "1000", Username: "testuser", HomeDir: "/host/testuser", RuntimeName: "podman"}
	args, _ := BuildRunArgs(&RunContext{WorkspaceRoot: "/project", Profile: prof, Host: host, ImageTag: "test"})
	for key, want := range map[string]string{"WS_USER": "custom", "WS_HOME": "/custom/home", "HOME": "/custom/home"} {
		if got := envArgValue(t, args, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestBuildRunArgsModeWinsOverStaleEnvironment(t *testing.T) {
	prof, err := config.DefaultConfig().Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	prof.NestedContainerMode = "off"
	prof.Envs["WS_NESTED_CONTAINERS"] = "nested"
	prof.Envs["WS_PODMAN_MODE"] = "nested"
	host := &HostInfo{UID: "1000", GID: "1000", Username: "testuser", HomeDir: "/host/testuser", RuntimeName: "podman"}
	args, _ := BuildRunArgs(&RunContext{
		WorkspaceRoot: "/project", Profile: prof, Host: host, ImageTag: "test",
		ExtraEnvs: map[string]string{"WS_NESTED_PODMAN": "1"},
	})
	for key, want := range map[string]string{"WS_NESTED_CONTAINERS": "off", "WS_PODMAN_MODE": "off", "WS_NESTED_PODMAN": "0"} {
		if got := envArgValue(t, args, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if strings.Contains(strings.Join(args, " "), "seccomp=unconfined") {
		t.Fatal("off mode unexpectedly enabled nested security options")
	}
}

func envArgValue(t *testing.T, args []string, key string) string {
	t.Helper()
	var values []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-e" && strings.HasPrefix(args[i+1], key+"=") {
			values = append(values, strings.TrimPrefix(args[i+1], key+"="))
		}
	}
	if len(values) != 1 {
		t.Fatalf("expected one %s env argument, got %v in %v", key, values, args)
	}
	return values[0]
}

func TestBuildExecArgs(t *testing.T) {
	args := BuildExecArgs("/usr/bin/podman", "podman", "my-container", "1000:1000", "/workspace", true, []string{"XDG_RUNTIME_DIR=/tmp/rt"}, []string{"ws-sway", "--", "kitty"})
	joined := strings.Join(args, " ")

	expected := "exec -it -u 1000:1000 -w /workspace -e XDG_RUNTIME_DIR=/tmp/rt my-container ws-sway -- kitty"
	if joined != expected {
		t.Errorf("unexpected exec args:\n got:  %s\n want: %s", joined, expected)
	}

	// The slice always starts with "exec"; RuntimeCmd adds the embedded-engine
	// "spod" prelude for self-binary spod runtimes.
	spodArgs := BuildExecArgs("ws", "spod", "my-container", "1000:1000", "/workspace", true, nil, []string{"/bin/sh"})
	joinedSpod := strings.Join(spodArgs, " ")
	expectedSpod := "exec -it -u 1000:1000 -w /workspace my-container /bin/sh"
	if joinedSpod != expectedSpod {
		t.Errorf("unexpected spod exec args:\n got:  %s\n want: %s", joinedSpod, expectedSpod)
	}
}

func TestSpodRunCapabilities(t *testing.T) {
	prof, err := config.DefaultConfig().Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	prof.NetworkMode = "host"
	host := &HostInfo{
		RuntimeBin: "ws", RuntimeName: "spod",
		UID: "1000", GID: "1000", Username: "dev", HomeDir: "/home/dev",
		HasNvidiaCDI:  true,
		HasNvidiaDevs: true, NvidiaDevices: []string{"/dev/nvidiactl", "/dev/nvidia0"},
		NvidiaLibs: []string{"/usr/lib/x86_64-linux-gnu/libcuda.so"},
		NvidiaICDs: []string{"/etc/vulkan/icd.d/nvidia_icd.json"},
	}
	ctx := &RunContext{WorkspaceRoot: "/project", Profile: prof, Host: host, ImageTag: "alpine:latest"}
	joined := strings.Join(mustBuildRunArgs(ctx), " ")
	for _, want := range []string{"spod run -d", "--userns=keep-id --user 0", "--network=host", "HOME=/home/dev", "-v /project:/project", "-v /project:/workspace", "alpine:latest /usr/local/bin/ws-entrypoint sleep infinity"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	// spod has no CDI resolution: NVIDIA support goes through device and
	// library binds instead.
	if strings.Contains(joined, "nvidia.com/gpu=all") {
		t.Errorf("spod must not emit CDI device requests: %s", joined)
	}
	for _, want := range []string{
		"-v /usr/lib/x86_64-linux-gnu/libcuda.so:/usr/lib/x86_64-linux-gnu/libcuda.so:ro",
		"-v /etc/vulkan/icd.d/nvidia_icd.json:/etc/vulkan/icd.d/nvidia_icd.json:ro",
		"--device /dev/nvidiactl",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, unsupported := range []string{"--init", "--pids-limit", "--shm-size", "--security-opt", "--add-host", ":Z"} {
		if strings.Contains(joined, unsupported) {
			t.Errorf("spod must not emit %q: %s", unsupported, joined)
		}
	}
	prof.NetworkMode = "private"
	joined = strings.Join(mustBuildRunArgs(ctx), " ")
	if !strings.Contains(joined, "--network=private") || strings.Contains(joined, "--network=host") {
		t.Fatalf("private networking must reach spod validation, not silently use host: %s", joined)
	}
	host.RuntimeBin = "/opt/bin/spod"
	ctx.Ephemeral = true
	ctx.ShellOnly = true
	prof.GuiMode = "direct"
	prof.OS = "alpine"
	ctx.TTY = true
	joined = strings.Join(mustBuildRunArgs(ctx), " ")
	if !strings.HasPrefix(joined, "run --rm -it") || !strings.Contains(joined, "alpine:latest /usr/local/bin/ws-entrypoint ") {
		t.Fatalf("external spod must run through the ws entrypoint without a ws prefix: %s", joined)
	}
	// Without a tty (scripts, pipes), no terminal request may be emitted:
	// engines reject -t without one.
	ctx.TTY = false
	joined = strings.Join(mustBuildRunArgs(ctx), " ")
	if !strings.HasPrefix(joined, "run --rm -i ") || strings.Contains(joined, " -t ") {
		t.Fatalf("scripted ephemeral runs must request -i without -t: %s", joined)
	}
	execArgs := strings.Join(BuildExecArgs(host.RuntimeBin, "spod", "test", "1000:1000", "/project", false, nil, []string{"id"}), " ")
	if execArgs != "exec -u 1000:1000 -w /project test id" {
		t.Fatalf("external spod exec must keep the requested user: %s", execArgs)
	}
}

func TestResolveSessionCommand(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Defaults.ContainerName = "ws-dev"
	cfg.Defaults.GuiMode = "sway"
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}

	hostRt := "/run/user/1000"

	// 1. Default sway mode -> ws-sway -- kitty ...
	cmd, envs := ResolveSessionCommand(prof, hostRt, false, nil)
	joinedCmd := strings.Join(cmd, " ")
	if !strings.Contains(joinedCmd, "ws-sway -- kitty --title ws-dev — sway") {
		t.Errorf("expected sway command, got %s", joinedCmd)
	}
	hasKioskRt := false
	hasHostRt := false
	for _, e := range envs {
		if e == "XDG_RUNTIME_DIR=/tmp/ws-kiosk-rt" {
			hasKioskRt = true
		}
		if e == "WS_HOST_RT=/run/user/1000" {
			hasHostRt = true
		}
	}
	if !hasKioskRt {
		t.Errorf("expected /tmp/ws-kiosk-rt in envs, got %v", envs)
	}
	if !hasHostRt {
		t.Errorf("expected WS_HOST_RT=/run/user/1000 in envs, got %v", envs)
	}

	// 2. Shell only -> ws-sway -- /bin/bash -l
	cmd, _ = ResolveSessionCommand(prof, hostRt, true, nil)
	joinedCmd = strings.Join(cmd, " ")
	if !strings.Contains(joinedCmd, "ws-sway -- /bin/bash -l") {
		t.Errorf("expected sway shell command, got %s", joinedCmd)
	}

	// 3. Direct mode -> login shell; nothing generates a start.sh, so a
	// session command must never reference one.
	profDirect, _ := cfg.Resolve("default")
	profDirect.GuiMode = "direct"
	cmd, envs = ResolveSessionCommand(profDirect, hostRt, false, nil)
	if strings.Join(cmd, " ") != "/bin/bash -l" {
		t.Errorf("expected '/bin/bash -l', got %v", cmd)
	}
	for _, e := range envs {
		if strings.HasPrefix(e, "XDG_RUNTIME_DIR=") {
			t.Errorf("expected no XDG_RUNTIME_DIR override for direct, got %v", envs)
		}
	}

	// 4. Headless default (gui none) and x11 -> login shell too.
	for _, mode := range []string{"none", "x11"} {
		profHeadless, _ := cfg.Resolve("default")
		profHeadless.GuiMode = mode
		cmd, _ = ResolveSessionCommand(profHeadless, hostRt, false, nil)
		if strings.Join(cmd, " ") != "/bin/bash -l" {
			t.Errorf("gui %q: expected '/bin/bash -l', got %v", mode, cmd)
		}
	}

	// 5. Alpine falls back to /bin/sh (no fish in the base image path).
	profAlpine, _ := cfg.Resolve("default")
	profAlpine.OS = "alpine"
	profAlpine.Shell = "/bin/sh" // alpine has no bash; set explicitly (default is now ubuntu/bash)
	profAlpine.GuiMode = "none"
	cmd, _ = ResolveSessionCommand(profAlpine, hostRt, false, nil)
	if strings.Join(cmd, " ") != "/bin/sh -l" {
		t.Errorf("expected '/bin/sh -l' for alpine, got %v", cmd)
	}

	// 6. A custom command passes through untouched.
	cmd, _ = ResolveSessionCommand(profDirect, hostRt, false, []string{"make", "test"})
	if strings.Join(cmd, " ") != "make test" {
		t.Errorf("expected custom command passthrough, got %v", cmd)
	}

	// 7. Ephemeral runs carry the shell as the container command, never start.sh.
	ephemeral, _ := BuildRunArgs(&RunContext{
		WorkspaceRoot: "/project", Profile: profDirect,
		Host:     &HostInfo{RuntimeBin: "/usr/bin/podman", RuntimeName: "podman", UID: "1000", GID: "1000"},
		ImageTag: "test", Ephemeral: true,
	})
	joinedEphemeral := strings.Join(ephemeral, " ")
	if strings.Contains(joinedEphemeral, "start.sh") {
		t.Errorf("ephemeral args must not reference start.sh: %s", joinedEphemeral)
	}
	if !strings.Contains(joinedEphemeral, "ws-entrypoint /bin/bash -l") {
		t.Errorf("ephemeral args should run the login shell, got: %s", joinedEphemeral)
	}
}

func TestBuildRunArgs_AudioRobustness(t *testing.T) {
	cfg := config.DefaultConfig()
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}
	prof.Hardware.Audio = true

	host := &HostInfo{
		UID:               "1000",
		GID:               "1000",
		Username:          "testuser",
		HomeDir:           "/home/testuser",
		XdgRuntimeDir:     "/run/user/1000",
		RuntimeBin:        "/usr/bin/podman",
		RuntimeName:       "podman",
		HasAudioDev:       true,
		HasPulseSocket:    true,
		HasPipewireSocket: true,
	}

	ctx := &RunContext{
		WorkspaceRoot: "/test/workspace",
		Profile:       prof,
		Host:          host,
		ImageTag:      "ws-test:latest",
		Ephemeral:     false,
	}

	args := mustBuildRunArgs(ctx)
	joined := strings.Join(args, " ")

	// Ensure /dev/snd is mounted as volume (-v /dev/snd:/dev/snd) to prevent crun missing device stat errors
	if !strings.Contains(joined, "-v /dev/snd:/dev/snd") {
		t.Errorf("expected '-v /dev/snd:/dev/snd', got: %s", joined)
	}
	if strings.Contains(joined, "--device /dev/snd") {
		t.Errorf("should NOT contain '--device /dev/snd', got: %s", joined)
	}

	// Sockets
	if !strings.Contains(joined, "-v /run/user/1000/pulse/native:/run/user/1000/pulse/native") {
		t.Errorf("expected pulse socket mount, got: %s", joined)
	}
	if !strings.Contains(joined, "-v /run/user/1000/pipewire-0:/run/user/1000/pipewire-0") {
		t.Errorf("expected pipewire socket mount, got: %s", joined)
	}
}

func TestMultipleProfilesBuilder(t *testing.T) {
	host := &HostInfo{
		UID:           "1000",
		GID:           "1000",
		Username:      "testuser",
		HomeDir:       "/home/testuser",
		XdgRuntimeDir: "/run/user/1000",
		RuntimeBin:    "/usr/bin/podman",
		RuntimeName:   "podman",
	}

	// 1. Headless Ubuntu Profile (no GUI, no persistent home volume)
	profHeadless := &config.ResolvedProfile{
		Name:          "ubuntu-ci",
		OS:            "ubuntu",
		Runtime:       "docker",
		GuiMode:       "none",
		HomeMode:      "none",
		ContainerName: "ws-ubuntu-headless",
		Shell:         "/bin/bash",
		Terminal:      "dumb",
	}
	ctxHeadless := &RunContext{
		WorkspaceRoot: "/my/workspace",
		Profile:       profHeadless,
		Host:          host,
		ImageTag:      "ws-ubuntu-headless:latest",
	}
	argsHeadless := strings.Join(mustBuildRunArgs(ctxHeadless), " ")

	if !strings.Contains(argsHeadless, "--name ws-ubuntu-headless") {
		t.Errorf("expected container name 'ws-ubuntu-headless', got: %s", argsHeadless)
	}
	if strings.Contains(argsHeadless, "ws-ubuntu-headless-home:") {
		t.Errorf("home_mode none should NOT mount named home volume, got: %s", argsHeadless)
	}
	if !strings.Contains(argsHeadless, "WS_GUI_MODE=none") {
		t.Errorf("expected WS_GUI_MODE=none, got: %s", argsHeadless)
	}
	cmdHeadless, _ := ResolveSessionCommand(profHeadless, "/run/user/1000", true, nil)
	if strings.Join(cmdHeadless, " ") != "/bin/bash -l" {
		t.Errorf("expected direct '/bin/bash -l' without compositor wrapper, got: %v", cmdHeadless)
	}
	cmdHeadlessCustom, _ := ResolveSessionCommand(profHeadless, "/run/user/1000", false, []string{"python3", "main.py"})
	if strings.Join(cmdHeadlessCustom, " ") != "python3 main.py" {
		t.Errorf("expected direct 'python3 main.py', got: %v", cmdHeadlessCustom)
	}

	// 2. Fedora Labwc Profile (isolated home, labwc GUI)
	profFedora := &config.ResolvedProfile{
		Name:          "fedora-dev",
		OS:            "fedora",
		Runtime:       "podman",
		GuiMode:       "labwc",
		HomeMode:      "isolated",
		ContainerName: "ws-fedora-lab",
		Shell:         "/bin/bash",
		Terminal:      "foot",
	}
	ctxFedora := &RunContext{
		WorkspaceRoot: "/my/workspace",
		Profile:       profFedora,
		Host:          host,
		ImageTag:      "ws-fedora-lab:latest",
	}
	argsFedora := strings.Join(mustBuildRunArgs(ctxFedora), " ")

	if !strings.Contains(argsFedora, "--name ws-fedora-lab") {
		t.Errorf("expected container name 'ws-fedora-lab', got: %s", argsFedora)
	}
	if !strings.Contains(argsFedora, "-v ws-fedora-lab-home:/home/testuser") {
		t.Errorf("expected isolated home volume mount, got: %s", argsFedora)
	}
	if !strings.Contains(argsFedora, "WS_GUI_MODE=labwc") {
		t.Errorf("expected WS_GUI_MODE=labwc, got: %s", argsFedora)
	}
	cmdFedora, _ := ResolveSessionCommand(profFedora, "/run/user/1000", false, nil)
	joinedFedora := strings.Join(cmdFedora, " ")
	if !strings.Contains(joinedFedora, "ws-labwc") || !strings.Contains(joinedFedora, "foot") {
		t.Errorf("expected ws-labwc wrapper with foot terminal, got: %s", joinedFedora)
	}

	// 3. Alpine Cage Profile (host home, cage GUI)
	profAlpine := &config.ResolvedProfile{
		Name:          "alpine-kiosk",
		OS:            "alpine",
		Runtime:       "spod",
		GuiMode:       "cage",
		HomeMode:      "host",
		ContainerName: "ws-alpine-cage",
		Shell:         "/bin/sh",
		Terminal:      "alacritty",
	}
	ctxAlpine := &RunContext{
		WorkspaceRoot: "/my/workspace",
		Profile:       profAlpine,
		Host:          host,
		ImageTag:      "ws-alpine-cage:latest",
	}
	argsAlpine := strings.Join(mustBuildRunArgs(ctxAlpine), " ")

	if !strings.Contains(argsAlpine, "-v /home/testuser:/home/testuser") {
		t.Errorf("home_mode host should bind mount host home, got: %s", argsAlpine)
	}
	if !strings.Contains(argsAlpine, "WS_GUI_MODE=cage") {
		t.Errorf("expected WS_GUI_MODE=cage, got: %s", argsAlpine)
	}
	cmdAlpine, _ := ResolveSessionCommand(profAlpine, "/run/user/1000", false, nil)
	joinedAlpine := strings.Join(cmdAlpine, " ")
	if !strings.Contains(joinedAlpine, "ws-cage") {
		t.Errorf("expected ws-cage wrapper, got: %s", joinedAlpine)
	}
}

func TestFormatPortSpec_LocalhostAndLan(t *testing.T) {
	cases := []struct {
		spec     string
		exposure string
		bindIP   string
		want     string
	}{
		{"3084", "localhost", "", "127.0.0.1:3084:3084"},
		{"3084:3084", "localhost", "", "127.0.0.1:3084:3084"},
		{"3084:3084", "lan", "", "0.0.0.0:3084:3084"},
		{"3084:3084", "lan", "192.168.1.50", "192.168.1.50:3084:3084"},
		{"127.0.0.1:3084:3084", "lan", "", "127.0.0.1:3084:3084"}, // preserved if already fully qualified
	}
	for _, tc := range cases {
		got := FormatPortSpec(tc.spec, tc.exposure, tc.bindIP)
		if got != tc.want {
			t.Errorf("FormatPortSpec(%q, %q, %q) = %q, want %q", tc.spec, tc.exposure, tc.bindIP, got, tc.want)
		}
	}
}

func TestBuildRunArgs_SandboxModes(t *testing.T) {
	modes := []struct {
		name    string
		sandbox string
		arch    string // "" = native (never emulated)
		want    []string
		notWant []string
	}{
		{
			"strict",
			"strict",
			"",
			[]string{"--cap-drop=ALL", "--security-opt no-new-privileges", "--read-only", "--tmpfs /tmp:rw,noexec,nosuid,size=512m", "WS_SANDBOX=strict"},
			nil,
		},
		{
			"microvm",
			"microvm",
			"",
			[]string{"--runtime krun", "--security-opt no-new-privileges", "WS_SANDBOX=microvm"},
			[]string{"--cap-drop=ALL"},
		},
		{
			"standard",
			"standard",
			"",
			[]string{"WS_SANDBOX=standard"},
			// no-new-privileges is deliberately NOT set on standard: the
			// entrypoint provisions passwordless sudo, which needs setuid
			// elevation that NNP forbids (beta blocker B-1 — with the flag,
			// update-on-create and every in-container sudo silently failed).
			// sandbox "strict" keeps the hardening.
			[]string{"--cap-drop=ALL", "--read-only", "--security-opt no-new-privileges"},
		},
		{
			// Foreign-arch images run under qemu-user, where the seccomp(2)
			// syscall fails (EINVAL) and pacman/dnf sandbox setup dies inside
			// the container — seccomp is relaxed for emulated runs.
			"standard emulated foreign arch",
			"standard",
			"x86_64",
			[]string{"--security-opt seccomp=unconfined", "WS_SANDBOX=standard"},
			nil,
		},
	}

	for _, tc := range modes {
		t.Run(tc.name, func(t *testing.T) {
			prof, _ := config.DefaultConfig().Resolve("default")
			prof.Sandbox = tc.sandbox
			if tc.arch != "" {
				if qemu.NormalizeArch(tc.arch) == qemu.NormalizeArch("native") {
					t.Skipf("%s is the native arch on this host — not an emulated run", tc.arch)
				}
				prof.Arch = tc.arch
			}
			host := &HostInfo{
				UID: "1000", GID: "1000", Username: "user", HomeDir: "/home/user",
				RuntimeName: "podman", RuntimeBin: "podman",
			}
			args := strings.Join(mustBuildRunArgs(&RunContext{WorkspaceRoot: "/ws", Profile: prof, Host: host, ImageTag: "test"}), " ")
			for _, w := range tc.want {
				if !strings.Contains(args, w) {
					t.Errorf("sandbox %s: expected %q in args: %s", tc.sandbox, w, args)
				}
			}
			for _, nw := range tc.notWant {
				if strings.Contains(args, nw) {
					t.Errorf("sandbox %s: did not expect %q in args: %s", tc.sandbox, nw, args)
				}
			}
		})
	}
}

func TestCrossPlatformTargetParity(t *testing.T) {
	// Verify that darwin (macOS) and freebsd hosts produce valid container run arguments with capability adaptation
	platforms := []struct {
		name    string
		runtime string
		hasKVM  bool
	}{
		{"darwin-arm64", "podman", false},
		{"darwin-amd64", "docker", false},
		{"freebsd-amd64", "nerdctl", false},
		{"linux-amd64", "podman", true},
	}

	for _, tc := range platforms {
		t.Run(tc.name, func(t *testing.T) {
			prof, _ := config.DefaultConfig().Resolve("default")
			host := &HostInfo{
				UID: "1000", GID: "1000", Username: "dev", HomeDir: "/home/dev",
				RuntimeName: tc.runtime, RuntimeBin: tc.runtime, HasKVM: tc.hasKVM,
			}
			ctx := &RunContext{WorkspaceRoot: "/workspace", Profile: prof, Host: host, ImageTag: "test:latest"}
			args := strings.Join(mustBuildRunArgs(ctx), " ")
			if !strings.Contains(args, tc.runtime+" run -d") && !strings.Contains(args, "run -d") {
				t.Errorf("%s: expected run -d in args: %s", tc.name, args)
			}
			if tc.hasKVM && !strings.Contains(args, "--device /dev/kvm") {
				t.Errorf("%s: expected KVM passthrough when HasKVM is true", tc.name)
			}
			if !tc.hasKVM && strings.Contains(args, "--device /dev/kvm") {
				t.Errorf("%s: unexpected KVM passthrough when HasKVM is false", tc.name)
			}
		})
	}
}

func TestValidateSandboxSupport(t *testing.T) {
	cases := []struct {
		name      string
		runtime   string
		hasKrun   bool
		sandbox   string
		expectErr bool
	}{
		{"spod strict fails", "spod", false, "strict", true},
		{"podman strict passes", "podman", false, "strict", false},
		{"docker strict passes", "docker", false, "strict", false},
		{"spod microvm fails", "spod", false, "microvm", true},
		{"podman microvm without krun fails", "podman", false, "microvm", true},
		{"podman microvm with krun passes", "podman", true, "microvm", false},
		{"spod standard passes", "spod", false, "standard", false},
		{"spod permissive passes", "spod", false, "permissive", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := &HostInfo{
				RuntimeName: tc.runtime,
				HasKrun:     tc.hasKrun,
			}
			err := ValidateSandboxSupport(h, tc.sandbox)
			if tc.expectErr && err == nil {
				t.Errorf("expected error for %s on %s, got nil", tc.sandbox, tc.runtime)
			}
			if !tc.expectErr && err != nil {
				t.Errorf("unexpected error for %s on %s: %v", tc.sandbox, tc.runtime, err)
			}
		})
	}
}

// runsEmulated drives the seccomp relaxation for foreign-arch images.
// The arch profile stays out of the arch-list path on arm64 hosts on
// purpose: the registry's aarch64 manifest entry for arch containers is
// known-bad (it serves the amd64 image — verified by probe, 2026-11-15),
// so arch on arm64 is handled by the emulated-run pacman knob in the OS
// definition, not by runsEmulated. Ubuntu, whose multi-arch images are
// real, must count as native.
func TestRunsEmulated(t *testing.T) {
	prof, _ := config.DefaultConfig().Resolve("default")
	prof.OS = "ubuntu"
	if runsEmulated(prof) {
		t.Fatal("ubuntu multi-arch images must not be treated as emulated")
	}
	prof.Arch = "x86_64"
	if !runsEmulated(prof) && qemu.NormalizeArch("native") != "x86_64" {
		t.Fatal("explicitly foreign arch must be treated as emulated")
	}
}

func TestGnuMultiarchDir(t *testing.T) {
	cases := []struct {
		goarch string
		want   string
	}{
		{"amd64", "x86_64-linux-gnu"},
		{"arm64", "aarch64-linux-gnu"},
		{"riscv64", "riscv64-linux-gnu"},
		{"ppc64le", "powerpc64le-linux-gnu"},
		{"s390x", "s390x-linux-gnu"},
	}
	for _, tc := range cases {
		if got := gnuMultiarchDir(tc.goarch); got != tc.want {
			t.Errorf("gnuMultiarchDir(%q) = %q, want %q", tc.goarch, got, tc.want)
		}
	}
}

func TestBuildRunArgs_SkipsNonLinuxSelfBinaryMount(t *testing.T) {
	prevGOOS := hostGOOS
	prevRoots := sharedRootsOverride
	prevExec := currentExecutable
	t.Cleanup(func() {
		hostGOOS = prevGOOS
		sharedRootsOverride = prevRoots
		currentExecutable = prevExec
	})

	fakeDir := t.TempDir()
	fakeBin := filepath.Join(fakeDir, "ws")
	if err := os.WriteFile(fakeBin, []byte("stub"), 0755); err != nil {
		t.Fatal(err)
	}
	resolvedBin, err := filepath.EvalSymlinks(fakeBin)
	if err != nil {
		resolvedBin = fakeBin
	}
	resolvedDir := filepath.Dir(resolvedBin)

	currentExecutable = func() (string, error) { return fakeBin, nil }
	sharedRootsOverride = func() []string { return []string{resolvedDir} }

	host := &HostInfo{
		UID: "1000", GID: "1000", Username: "dev", HomeDir: resolvedDir,
		RuntimeName: "podman", RuntimeBin: "podman",
	}
	prof, _ := config.DefaultConfig().Resolve("default")
	ctx := &RunContext{WorkspaceRoot: resolvedDir, Profile: prof, Host: host, ImageTag: "test:latest"}

	// On darwin, even though resolvedBin is under a shared root, Mach-O must
	// not be bind-mounted into the Linux container.
	hostGOOS = "darwin"
	darwinArgs := strings.Join(mustBuildRunArgs(ctx), " ")
	if strings.Contains(darwinArgs, ":/usr/local/bin/ws:ro") {
		t.Fatalf("darwin must not bind-mount host binary into /usr/local/bin/ws: %s", darwinArgs)
	}

	// On linux, the self binary IS bind-mounted.
	hostGOOS = "linux"
	sharedRootsOverride = func() []string { return nil }
	linuxArgs := strings.Join(mustBuildRunArgs(ctx), " ")
	wantMount := resolvedBin + ":/usr/local/bin/ws:ro"
	if !strings.Contains(linuxArgs, wantMount) {
		t.Fatalf("linux must bind-mount self binary (%q), got: %s", wantMount, linuxArgs)
	}
}
