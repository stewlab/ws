package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/qemu"
	"ws/internal/runtimemod"
)

// runsEmulated reports whether the requested OS image will execute under
// qemu-user emulation: either the profile arch is explicitly foreign, or the
// OS publishes no image for the host architecture (e.g. Arch is x86_64-only,
// so arch='native' on an arm64 host still emulates).
func runsEmulated(p *config.ResolvedProfile) bool {
	hostArch := qemu.NormalizeArch("native")
	if qemu.NormalizeArch(p.Arch) != hostArch {
		return true
	}
	def, err := osinfo.Get(p.OS)
	if err != nil || len(def.SupportedArches) == 0 {
		return false
	}
	for _, a := range def.SupportedArches {
		if qemu.NormalizeArch(a) == hostArch {
			return false
		}
	}
	return true
}

// PlatformFor returns the OCI platform ("linux/amd64", "linux/arm64", ...) that
// builds and runs must pin for a profile, or "" when the profile's arch matches
// the host — the engine's own resolution is already correct there. Pinning is
// what makes arch = "x86_64" real on a multi-arch image: without it the engine
// resolves to the host arch at pull time and the foreign arch is silently
// ignored.
func PlatformFor(p *config.ResolvedProfile) string {
	a := qemu.NormalizeArch(p.Arch)
	if a == qemu.HostArch() {
		return ""
	}
	return "linux/" + qemu.OCIArch(a)
}

// PlatformFlagsFor returns the engine platform flag argv (e.g. --platform linux/arm64)
// for an explicit target architecture when the runtime supports multi_arch.
func PlatformFlagsFor(h *HostInfo, arch string) []string {
	if arch == "" || !capsFor(h).Bool("multi_arch") {
		return nil
	}
	pf := "linux/" + qemu.OCIArch(arch)
	return defFragment(h, "platform", map[string]string{"platform": pf})
}

// X11Display returns the DISPLAY value a GUI session should use inside the
// container. With a bind-mountable host X11 socket (Linux hosts) it is the
// bare unix form ":N"; otherwise — engine-VM hosts such as macOS with
// XQuartz, where no X socket crosses the VM boundary — it is the TCP form
// "<display-host>:N", with the display host taken from the runtime module's
// [gui] x11_display_host (default host.containers.internal) and reached via
// the engine's host bridge (gvproxy/port-forwarding terminates on the host).
func X11Display(h *HostInfo) string {
	num := x11DisplayNumber(os.Getenv("DISPLAY"))
	if h.HasX11Socket {
		return ":" + num
	}
	host := "host.containers.internal"
	if h.Def != nil && h.Def.Gui.X11DisplayHost != "" {
		host = h.Def.Gui.X11DisplayHost
	}
	return host + ":" + num
}

// x11DisplayNumber extracts the display number from a DISPLAY value
// (":1.0" → "1", "localhost:10.0" → "10"), falling back to "0" when unset
// or unparseable; the screen component is deliberately dropped (screen 0).
func x11DisplayNumber(display string) string {
	i := strings.LastIndex(display, ":")
	if i < 0 {
		return "0"
	}
	rest := display[i+1:]
	if j := strings.Index(rest, "."); j >= 0 {
		rest = rest[:j]
	}
	if n, err := strconv.Atoi(rest); err == nil && n >= 0 {
		return rest
	}
	return "0"
}

// UsesX11TCP reports whether a GUI session reaches the host X server over
// the engine's host bridge (TCP) instead of a bind-mounted unix socket:
// x11 whenever no host X socket exists, and direct on hosts with neither
// Wayland nor an X socket (macOS, where "direct" means XQuartz TCP).
func UsesX11TCP(h *HostInfo, guiMode string) bool {
	if h.HasX11Socket {
		return false
	}
	switch guiMode {
	case "x11":
		return true
	case "direct":
		return !h.HasWayland
	}
	return false
}

// RunContext holds all resolved inputs required to build container runtime command lines.
type RunContext struct {
	WorkspaceRoot string
	Profile       *config.ResolvedProfile
	Host          *HostInfo
	ImageTag      string
	Ephemeral     bool
	Detach        bool
	// TTY gates the pseudo-terminal request for ephemeral runs: scripts
	// and pipes have no tty, and engines reject -t without one.
	TTY           bool
	ShellOnly     bool
	IsBaseImage   bool
	CustomCommand []string
	ExtraMounts   []config.MountSpec
	ExtraEnvs     map[string]string
}

// ResolveSessionCommand determines the exact command and environment overrides to run inside the container.
func ResolveSessionCommand(p *config.ResolvedProfile, hostRuntimeDir string, shellOnly bool, customCommand []string, isBaseImage ...bool) ([]string, []string) {
	var envs []string
	if hostRuntimeDir != "" {
		envs = append(envs, fmt.Sprintf("WS_HOST_RT=%s", hostRuntimeDir))
	}
	if wl := os.Getenv("WAYLAND_DISPLAY"); wl != "" {
		envs = append(envs, fmt.Sprintf("WAYLAND_DISPLAY=%s", wl))
	}
	if term := os.Getenv("TERM"); term != "" {
		envs = append(envs, fmt.Sprintf("TERM=%s", term))
	}
	if ct := os.Getenv("COLORTERM"); ct != "" {
		envs = append(envs, fmt.Sprintf("COLORTERM=%s", ct))
	}

	if len(customCommand) > 0 {
		switch p.GuiMode {
		case "sway":
			envs = append(envs, "XDG_RUNTIME_DIR=/tmp/ws-kiosk-rt")
			return append([]string{"ws-sway", "--"}, customCommand...), envs
		case "labwc":
			envs = append(envs, "XDG_RUNTIME_DIR=/tmp/ws-kiosk-rt")
			return append([]string{"ws-labwc", "--"}, customCommand...), envs
		case "cage":
			envs = append(envs, "XDG_RUNTIME_DIR=/tmp/ws-cage-rt")
			return append([]string{"ws-cage", "-d", "--"}, customCommand...), envs
		default:
			return customCommand, envs
		}
	}

	terminal := p.Terminal
	if terminal == "" {
		terminal = "kitty"
	}

	base := len(isBaseImage) > 0 && isBaseImage[0]
	shell := p.Shell
	if base {
		if p.OS == "alpine" {
			shell = "/bin/sh"
		} else {
			shell = "/bin/bash"
		}
	} else if shell == "" || ((p.OS == "alpine" || p.OS == "freebsd") && shell == "/usr/bin/fish") {
		// The arch-flavored default points at a path those images don't
		// carry (freebsd fish lives in /usr/local/bin); fall back to sh.
		shell = "/bin/sh"
	}

	switch p.GuiMode {
	case "sway":
		envs = append(envs, "XDG_RUNTIME_DIR=/tmp/ws-kiosk-rt")
		if shellOnly || base {
			return []string{"ws-sway", "--", shell, "-l"}, envs
		}
		title := fmt.Sprintf("%s — sway", p.ContainerName)
		return []string{"ws-sway", "--", terminal, "--title", title}, envs

	case "labwc":
		envs = append(envs, "XDG_RUNTIME_DIR=/tmp/ws-kiosk-rt")
		if shellOnly || base {
			return []string{"ws-labwc", "--", shell, "-l"}, envs
		}
		title := fmt.Sprintf("%s — labwc", p.ContainerName)
		return []string{"ws-labwc", "--", terminal, "--title", title}, envs

	case "cage":
		envs = append(envs, "XDG_RUNTIME_DIR=/tmp/ws-cage-rt")
		if shellOnly || base {
			return []string{"ws-cage", "-d", "--", shell, "-l"}, envs
		}
		title := fmt.Sprintf("%s — cage", p.ContainerName)
		return []string{"ws-cage", "-d", "--", terminal, "--title", title}, envs

	default: // "direct", "none", "x11" — headless sessions get a login shell
		return []string{shell, "-l"}, envs
	}
}

// ValidateSandboxSupport checks whether the requested sandbox mode can be
// enforced by the active runtime module's capabilities.
func ValidateSandboxSupport(h *HostInfo, sandbox string) error {
	switch sandbox {
	case "strict":
		if h != nil && !capsFor(h).Bool("strict") {
			return fmt.Errorf("sandbox mode 'strict' is not supported by runtime %q (strict container hardening needs a runtime module with the strict capability — see `ws runtime list`)", h.RuntimeName)
		}
	case "microvm":
		if h == nil || !capsFor(h).Bool("microvm") || (!h.HasKrun && h.KrunBin == "") {
			rt := "unknown"
			if h != nil && h.RuntimeName != "" {
				rt = h.RuntimeName
			}
			return fmt.Errorf("sandbox mode 'microvm' is not supported by runtime %q (microvm hardware isolation needs a runtime module with the microvm capability and krun — see `ws runtime list`)", rt)
		}
	}
	return nil
}

// BuildRunArgs constructs the full argument slice for the runtime's run
// command (persistent or ephemeral). Requests the active runtime module
// cannot satisfy (e.g. nested containers without the nested_unmask
// capability) return an actionable error instead of a flag the engine will
// reject.
func BuildRunArgs(ctx *RunContext) ([]string, error) {
	p := ctx.Profile
	h := ctx.Host
	caps := capsFor(h)
	var args []string
	if h.RuntimeName == "spod" && isSelfBinary(h.RuntimeBin) {
		args = append(args, "spod")
	}
	args = append(args, "run")

	// Foreign-arch profiles pin their platform up front (see PlatformFor);
	// the engine then executes the image via its registered qemu-user
	// handlers, and runsEmulated below relaxes seccomp for it.
	if pf := PlatformFor(p); pf != "" && caps.Bool("multi_arch") {
		args = append(args, defFragment(h, "platform", map[string]string{"platform": pf})...)
	}

	if ctx.Ephemeral {
		args = append(args, "--rm")
		if ctx.Detach {
			args = append(args, "-d")
		} else if ctx.TTY {
			args = append(args, "-it")
		} else {
			// Keep stdin open for piped input, but no terminal request:
			// engines reject -t without a tty, which broke scripted runs.
			args = append(args, "-i")
		}
	} else {
		// Persistent mode
		args = append(args, "-d")
	}

	containerName := p.ContainerName
	if containerName == "" {
		// Defensive: resolution derives ws-<directory> when unset; only
		// direct BuildRunArgs callers reach this fallback.
		containerName = config.DefaultContainerName(ctx.WorkspaceRoot)
	}
	args = append(args, "--name", containerName, "--hostname", containerName)

	// Labels to track configuration state
	args = append(args,
		"--label", fmt.Sprintf("ws.gui.mode=%s", p.GuiMode),
		"--label", fmt.Sprintf("ws.share.runtime=%s", p.ShareRuntime),
		"--label", "ws.init=1",
		"--label", fmt.Sprintf("ws.os=%s", p.OS),
	)

	// Rootless user mapping: the host user keeps its UID inside, so the
	// entrypoint (root) provisions a matching user that owns the binds.
	if isNativeRuntime(h.RuntimeName) || caps.Bool("keep_id") {
		args = append(args, "--userns=keep-id", "--user", "0")
	} else if fb := caps.KeepIDFallback; fb != "" {
		args = append(args, runtimemod.ExpandArgs(strings.Split(fb, " "), map[string]string{"uid": h.UID, "gid": h.GID})...)
	}

	if !isNativeRuntime(h.RuntimeName) {
		if caps.Bool("label_disable") {
			args = append(args, defFragment(h, "security_label_disable", nil)...)
		}
		sandboxMode := p.Sandbox
		if sandboxMode == "" {
			sandboxMode = "standard"
		}
		switch sandboxMode {
		case "strict":
			if !caps.Bool("strict") {
				return nil, unsupportedCapability(h.RuntimeName, "the strict sandbox", "strict container hardening needs the strict capability")
			}
			args = append(args, "--cap-drop=ALL")
			if caps.Bool("no_new_privileges") {
				args = append(args, defFragment(h, "security_no_new_privileges", nil)...)
			}
			if caps.Bool("read_only_rootfs") {
				args = append(args, "--read-only")
			}
			if caps.Bool("tmpfs") {
				args = append(args, "--tmpfs", "/tmp:rw,noexec,nosuid,size=512m", "--tmpfs", "/run:rw,noexec,nosuid,size=128m")
			}
		case "microvm":
			// ValidateSandboxSupport already gated the microvm capability.
			if h.HasKrun && h.KrunBin != "" {
				args = append(args, "--runtime", h.KrunBin)
			} else {
				args = append(args, "--runtime", "krun")
			}
			if caps.Bool("no_new_privileges") {
				args = append(args, defFragment(h, "security_no_new_privileges", nil)...)
			}
		default: // "standard" and "permissive"
			nested := p.NestedContainerMode == "nested"
			if nested && !caps.Bool("nested_unmask") {
				return nil, unsupportedCapability(h.RuntimeName, "nested containers", "nested isolation needs the nested_unmask capability")
			}
			if nested {
				args = append(args, "--security-opt", "seccomp=unconfined")
				args = append(args, defFragment(h, "security_unmask_all", nil)...)
			}
			// Foreign-arch images run under qemu-user emulation, where the
			// seccomp(2) syscall is unavailable (EINVAL through qemu) — pacman
			// and dnf then fail their own sandbox setup inside the container
			// ("error restricting syscalls via seccomp"). Relax seccomp for
			// emulated runs; native runs keep the profile.
			if runsEmulated(p) && !nested && caps.Bool("seccomp_profile") {
				args = append(args, "--security-opt", "seccomp=unconfined")
			}
			// No no-new-privileges for standard/permissive: the entrypoint
			// provisions passwordless sudo (the distrobox-style promise), and
			// sudo requires setuid elevation that NNP forbids — with the flag
			// set, every update command and in-container `sudo` failed while
			// sudoers looked perfectly provisioned. sandbox "strict" keeps it.
		}
		if caps.Bool("init_process") || caps.Bool("cgroup_pids") {
			if caps.Bool("init_process") {
				args = append(args, "--init")
			}
			if caps.Bool("cgroup_pids") {
				pidsLimit := p.PidsLimit
				if pidsLimit <= 0 {
					pidsLimit = 8192
				}
				args = append(args, "--pids-limit", fmt.Sprintf("%d", pidsLimit))
			}
		}
		if caps.Bool("shm_size") {
			shmSize := p.ShmSize
			if shmSize == "" {
				shmSize = "2g"
			}
			args = append(args, "--shm-size", shmSize)
		}
	}

	args = append(args, "-w", ctx.WorkspaceRoot)

	hostNet := p.NetworkMode == "host"
	if hostNet {
		if !isNativeRuntime(h.RuntimeName) && !caps.Bool("host_network") {
			return nil, unsupportedCapability(h.RuntimeName, "host networking", "host networking needs the host_network capability")
		}
		// On a non-Linux host the engine runs in a VM (podman machine, ...):
		// --network=host shares the VM's stack, not the machine the user is
		// sitting at, so services bound there are unreachable from the host
		// while the profile's ports silently go unpublished. When ports are
		// configured, publish them on private networking instead — that is
		// what reaches the real host. services.go mirrors this decision for
		// the container-side bind address.
		if hostGOOS != "linux" && len(p.Ports) > 0 && caps.Bool("port_publish") {
			fmt.Printf("[ws] note: network_mode=host shares the engine VM's network on %s, not this machine — using private networking and publishing the %d configured port(s).\n", hostGOOS, len(p.Ports))
			hostNet = false
		} else {
			args = append(args, "--network=host")
		}
	}
	if !hostNet {
		if h.RuntimeName == "spod" {
			// Preserve the request so spod rejects unsupported isolated networking.
			mode := p.NetworkMode
			if mode == "" {
				mode = "host"
			}
			args = append(args, "--network="+mode)
		} else {
			if caps.Bool("add_host_gateway") {
				args = append(args,
					"--add-host", "host.containers.internal:host-gateway",
					"--add-host", "host.docker.internal:host-gateway",
				)
			}
			if len(p.Ports) > 0 && !caps.Bool("port_publish") {
				return nil, unsupportedCapability(h.RuntimeName, "port publishing", "publishing ports needs the port_publish capability")
			}
			for _, portSpec := range p.Ports {
				portSpec = strings.TrimSpace(portSpec)
				if portSpec == "" {
					continue
				}
				exp := p.Exposure
				if exp == "" {
					exp = "localhost"
				}
				bindIP := ""
				pNum := portSpec
				if parts := strings.Split(portSpec, ":"); len(parts) > 0 {
					pNum = parts[len(parts)-1]
				}
				for _, svc := range p.Services {
					if svc.Port == pNum {
						if svc.Exposure != "" {
							exp = svc.Exposure
						}
						if svc.BindIP != "" {
							bindIP = svc.BindIP
						}
						break
					}
				}
				args = append(args, "-p", FormatPortSpec(portSpec, exp, bindIP))
			}
		}
	}

	// Mounts
	// 1. Home mount (mounted first so workspace inside home is not shadowed)
	containerHome := fmt.Sprintf("/home/%s", h.Username)
	mountLabel := ""
	sharedLabel := ""
	if caps.Bool("mount_opts") {
		mountLabel = ":Z"
		sharedLabel = ":z"
	}
	switch p.HomeMode {
	case "host":
		if err := checkBindVisible(h.HomeDir); err != nil {
			return nil, err
		}
		args = append(args, "-v", fmt.Sprintf("%s:%s", h.HomeDir, containerHome))
	case "isolated":
		if dir := p.HomeVolumeDir(); dir != "" {
			// home_volume points at a directory: the home lives there as a
			// plain bind mount, visible on the host and deletable with
			// `ws rm --volumes`, instead of inside engine storage.
			if err := checkBindVisible(dir); err != nil {
				return nil, err
			}
			args = append(args, "-v", fmt.Sprintf("%s:%s%s", dir, containerHome, mountLabel))
		} else {
			args = append(args, "-v", fmt.Sprintf("%s:%s", config.HomeVolumeName(containerName), containerHome))
		}
	case "none":
		// Ephemeral writable layer
	}
	// 2. Workspace mount at real host path and /workspace
	if err := checkBindVisible(ctx.WorkspaceRoot); err != nil {
		return nil, err
	}
	args = append(args, "-v", fmt.Sprintf("%s:%s%s", ctx.WorkspaceRoot, ctx.WorkspaceRoot, mountLabel))
	if ctx.WorkspaceRoot != "/workspace" {
		args = append(args, "-v", fmt.Sprintf("%s:/workspace%s", ctx.WorkspaceRoot, mountLabel))
	}

	// 3. Sockets (XDG Runtime Dir). x11 needs no Wayland socket — it talks
	// to the host X server directly (mount below / TCP on VM hosts).
	if p.GuiMode != "none" && p.GuiMode != "x11" && h.XdgRuntimeDir != "" {
		if p.ShareRuntime == "all" {
			args = append(args, "-v", fmt.Sprintf("%s:%s%s", h.XdgRuntimeDir, h.XdgRuntimeDir, sharedLabel))
		} else {
			// Minimal: wayland sockets, bus, pulse
			if h.HasWayland {
				targetSocks := []string{"wayland-0", "wayland-1"}
				if wl := os.Getenv("WAYLAND_DISPLAY"); wl != "" && wl != "wayland-0" && wl != "wayland-1" {
					targetSocks = append(targetSocks, wl)
				}
				for _, sock := range targetSocks {
					p := filepath.Join(h.XdgRuntimeDir, sock)
					if _, err := os.Stat(p); err == nil {
						args = append(args, "-v", fmt.Sprintf("%s:%s%s", p, p, sharedLabel))
					}
				}
			}
			if h.HasBusSocket {
				bus := filepath.Join(h.XdgRuntimeDir, "bus")
				args = append(args, "-v", fmt.Sprintf("%s:%s", bus, bus))
			}
		}
	}

	// X11 socket passthrough (gui_mode x11 on hosts with a local X server —
	// Linux). On VM-backed hosts (macOS/XQuartz) there is nothing to mount:
	// the session reaches the host X server over TCP instead (DISPLAY env
	// below + UsesX11TCP), with access granted via xhost on the host.
	if p.GuiMode == "x11" && h.HasX11Socket {
		args = append(args, "-v", "/tmp/.X11-unix:/tmp/.X11-unix")
	}

	// Audio sockets (PulseAudio & PipeWire)
	if p.Hardware.Audio {
		if h.HasPulseSocket {
			pulse := filepath.Join(h.XdgRuntimeDir, "pulse", "native")
			args = append(args, "-v", fmt.Sprintf("%s:%s", pulse, pulse))
		}
		if h.HasPipewireSocket {
			pw := filepath.Join(h.XdgRuntimeDir, "pipewire-0")
			args = append(args, "-v", fmt.Sprintf("%s:%s", pw, pw))
		}
	}

	// Shared podman socket
	if p.NestedContainerMode == "shared" && h.HasEngineSock {
		args = append(args, "-v", fmt.Sprintf("%s:%s", h.EngineSockPath, h.EngineSockPath))
	}

	if hostZoneShareable() && localtimeExists() {
		args = append(args, "-v", "/etc/localtime:/etc/localtime:ro")
	}

	// Hardware Devices
	if p.Hardware.GPU {
		if h.HasDRI {
			args = append(args, "-v", "/dev/dri:/dev/dri")
		}
		// CDI device requests are an external-runtime feature; spod has no
		// CDI resolution and rejects them, so bind NVIDIA nodes instead.
		if h.HasNvidiaCDI && caps.Bool("nvidia_cdi") {
			args = append(args, "--device", "nvidia.com/gpu=all")
		} else if h.HasNvidiaDevs {
			for _, lib := range h.NvidiaLibs {
				args = append(args, "-v", fmt.Sprintf("%s:%s:ro", lib, lib))
			}
			for _, icd := range h.NvidiaICDs {
				args = append(args, "-v", fmt.Sprintf("%s:%s:ro", icd, icd))
			}
			for _, dev := range h.NvidiaDevices {
				args = append(args, "--device", dev)
			}
		}
	}
	if p.Hardware.Audio && h.HasAudioDev {
		args = append(args, "-v", "/dev/snd:/dev/snd")
	}
	if p.Hardware.KVM && h.HasKVM {
		args = append(args, "--device", "/dev/kvm")
	}
	// Device requests fall back to the engine VM when the module fronts
	// one: host-side probes cannot see /dev nodes that live inside the VM
	// (no /dev/fuse on macOS, yet the podman machine has it — nested
	// rootless engines need it for fuse-overlayfs storage).
	vmDevices := caps.Bool("vm_device_passthrough")
	if h.HasFuse || (vmDevices && p.NestedContainerMode == "nested") {
		args = append(args, "--device", "/dev/fuse")
	}
	if p.NestedContainerMode == "nested" && (h.HasTun || vmDevices) {
		args = append(args, "--device", "/dev/net/tun")
	}

	// Mount host ws binary into /usr/local/bin/ws:ro so in-container services
	// like 'ws web' work out-of-the-box. Non-Linux host binaries (e.g. macOS
	// Mach-O) cannot execute inside the Linux container, so the bind is skipped
	// with a note on non-Linux hosts.
	if selfBin, err := currentExecutable(); err == nil && selfBin != "" {
		if resolved, rErr := filepath.EvalSymlinks(selfBin); rErr == nil {
			selfBin = resolved
		}
		if info, sErr := os.Stat(selfBin); sErr == nil && !info.IsDir() && !strings.HasSuffix(selfBin, ".test") {
			if ok, reason := shouldMountSelfBinary(selfBin); !ok {
				fmt.Fprintf(os.Stderr, "[ws] note: in-container `ws` unavailable: %s\n", reason)
			} else {
				args = append(args, "-v", fmt.Sprintf("%s:/usr/local/bin/ws:ro", selfBin))
			}
		}
	}

	// Configured mounts
	allMounts := append(p.Mounts, ctx.ExtraMounts...)
	for _, m := range allMounts {
		src := expandPath(m.Source, h.HomeDir)
		tgt := expandPath(m.Target, containerHome)
		if _, err := os.Stat(src); err == nil {
			// Existing sources must be bindable by the engine; missing
			// ones stay silently skipped (ensureHomeMountSources or the
			// user pre-creates them).
			if err := checkBindVisible(src); err != nil {
				return nil, err
			}
			spec := fmt.Sprintf("%s:%s", src, tgt)
			if m.Options != "" {
				spec += ":" + m.Options
			}
			args = append(args, "-v", spec)
		}
	}

	// ── Environment Variables ──
	nestedMode := p.NestedContainerMode
	if nestedMode == "" {
		nestedMode = "off"
	}
	nestedFlag := fmt.Sprintf("%d", boolToInt(nestedMode == "nested"))
	managedNestedEnvs := map[string]string{
		"WS_NESTED_PODMAN":     nestedFlag,
		"WS_NESTED_CONTAINERS": nestedMode,
		"WS_PODMAN_MODE":       nestedMode,
	}
	sandboxMode := p.Sandbox
	if sandboxMode == "" {
		sandboxMode = "standard"
	}
	exposureMode := p.Exposure
	if exposureMode == "" {
		exposureMode = "localhost"
	}
	bindAddr := "127.0.0.1"
	if exposureMode == "lan" {
		bindAddr = "0.0.0.0"
	}

	args = append(args,
		"-e", fmt.Sprintf("HOST_UID=%s", h.UID),
		"-e", fmt.Sprintf("HOST_GID=%s", h.GID),
		"-e", fmt.Sprintf("USER_NAME=%s", h.Username),
		"-e", fmt.Sprintf("WORKSPACE=%s", ctx.WorkspaceRoot),
		"-e", fmt.Sprintf("WS_GUI_MODE=%s", p.GuiMode),
		"-e", fmt.Sprintf("WS_SHARE_RUNTIME=%s", p.ShareRuntime),
		"-e", "WS_NESTED_PODMAN="+nestedFlag,
		"-e", "WS_NESTED_CONTAINERS="+nestedMode,
		"-e", "WS_PODMAN_MODE="+nestedMode,
		"-e", "WS_SANDBOX="+sandboxMode,
		"-e", "WS_EXPOSURE="+exposureMode,
		"-e", "WS_BIND_ADDR="+bindAddr,
		"-e", fmt.Sprintf("XDG_RUNTIME_DIR=%s", h.XdgRuntimeDir),
	)
	if h.XdgRuntimeDir != "" {
		args = append(args, "-e", fmt.Sprintf("WS_HOST_RT=%s", h.XdgRuntimeDir))
	}
	// x11 — and direct on VM hosts without Wayland — reach the host X server:
	// unix-socket form on socket hosts, TCP via the engine display host on VM
	// hosts (macOS/XQuartz; see X11Display). Host-side access is granted with
	// xhost (macOS: "xhost + 127.0.0.1" — the bridge terminates locally).
	if p.GuiMode == "x11" || UsesX11TCP(h, p.GuiMode) {
		args = append(args, "-e", "DISPLAY="+X11Display(h))
	}

	appendEnvOnce(&args, p.Envs, "WS_USER", h.Username)
	appendEnvOnce(&args, p.Envs, "WS_HOME", containerHome)
	if p.Shell != "" {
		appendEnvOnce(&args, p.Envs, "WS_CONTAINER_SHELL", p.Shell)
	}
	if p.HomeMode == "host" || p.HomeMode == "isolated" {
		home := containerHome
		if override := p.Envs["WS_HOME"]; override != "" {
			home = override
		}
		if override := ctx.ExtraEnvs["WS_HOME"]; override != "" {
			home = override
		}
		appendEnvOnce(&args, p.Envs, "HOME", home)
	}

	if term := os.Getenv("TERM"); term != "" {
		appendEnvOnce(&args, p.Envs, "TERM", term)
	}
	if ct := os.Getenv("COLORTERM"); ct != "" {
		appendEnvOnce(&args, p.Envs, "COLORTERM", ct)
	}
	if wl := os.Getenv("WAYLAND_DISPLAY"); wl != "" && p.GuiMode != "none" && p.GuiMode != "x11" {
		appendEnvOnce(&args, p.Envs, "WAYLAND_DISPLAY", wl)
	}

	appendUserEnvs(&args, p.Envs, managedNestedEnvs)
	appendUserEnvs(&args, ctx.ExtraEnvs, managedNestedEnvs)

	// Custom Entrypoint override if set
	if p.Entrypoint != "" {
		resolvedEntry := config.ResolveFilePath(p.Entrypoint, ctx.WorkspaceRoot)
		args = append(args, "--entrypoint", resolvedEntry)
	}

	args = append(args, ctx.ImageTag)

	if ctx.Ephemeral {
		cmd, _ := ResolveSessionCommand(p, h.XdgRuntimeDir, ctx.ShellOnly, ctx.CustomCommand, ctx.IsBaseImage)
		args = append(args, "/usr/local/bin/ws-entrypoint")
		args = append(args, cmd...)
	} else {
		// Persistent mode: keep-alive daemon process
		args = append(args, "/usr/local/bin/ws-entrypoint", "sleep", "infinity")
	}

	return args, nil
}

// BuildExecArgs constructs arguments for external or embedded runtime exec.
// The returned slice always starts with the "exec" subcommand; RuntimeCmd
// adds the embedded-engine "spod" prelude for self-binary spod runtimes, so
// callers pass the slice to RuntimeCmd unchanged.
func BuildExecArgs(runtimeBin, runtimeName, containerName, userSpec, workDir string, tty bool, extraEnvs []string, cmd []string) []string {
	var args []string
	args = append(args, "exec")
	if tty {
		args = append(args, "-it")
	}
	if userSpec != "" {
		args = append(args, "-u", userSpec)
	}
	if workDir != "" {
		args = append(args, "-w", workDir)
	}
	for _, e := range extraEnvs {
		args = append(args, "-e", e)
	}
	args = append(args, containerName)
	args = append(args, cmd...)
	return args
}

// PlatformBuildArgs returns the build-time platform argv for a profile,
// resolved through the runtime module's platform fragment so the flag
// spelling stays in module data. Empty when the profile is native-arch or
// the engine cannot run foreign platforms.
func PlatformBuildArgs(h *HostInfo, p *config.ResolvedProfile) []string {
	pf := PlatformFor(p)
	if pf == "" || !capsFor(h).Bool("multi_arch") {
		return nil
	}
	return defFragment(h, "platform", map[string]string{"platform": pf})
}

// BuildImageArgs constructs `podman build` arguments for a osinfo.
func BuildImageArgs(containerfilePath, buildContext, imageTag string, extraArgs []string) []string {
	args := []string{"build", "-t", imageTag, "-f", containerfilePath}
	args = append(args, extraArgs...)
	args = append(args, buildContext)
	return args
}

// currentExecutable is a test seam for os.Executable.
var currentExecutable = os.Executable

func shouldMountSelfBinary(selfBin string) (bool, string) {
	if hostGOOS != "linux" {
		return false, fmt.Sprintf("host binary is not a Linux ELF (%s)", hostGOOS)
	}
	if err := checkBindVisible(selfBin); err != nil {
		return false, err.Error()
	}
	return true, ""
}

func appendEnvOnce(args *[]string, envs map[string]string, key, fallback string) {
	if _, ok := envs[key]; !ok {
		*args = append(*args, "-e", fmt.Sprintf("%s=%s", key, fallback))
	}
}

func appendUserEnvs(args *[]string, envs, managed map[string]string) {
	for key, value := range envs {
		if selected, ok := managed[key]; ok {
			if value != selected {
				fmt.Fprintf(os.Stderr, "[ws] Warning: ignoring %s=%q; nested container mode sets it to %q.\n", key, value, selected)
			}
			continue
		}
		*args = append(*args, "-e", fmt.Sprintf("%s=%s", key, value))
	}
}

func expandPath(p, home string) string {
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	if p == "~" {
		return home
	}
	return p
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// FormatPortSpec formats a port mapping ("3084" or "3084:3084") with an explicit bind address
// ("127.0.0.1:3084:3084" for localhost, "0.0.0.0:3084:3084" for lan).
func FormatPortSpec(portSpec, exposure, bindIP string) string {
	portSpec = strings.TrimSpace(portSpec)
	if portSpec == "" {
		return ""
	}
	if strings.Count(portSpec, ":") >= 2 {
		return portSpec
	}
	if !strings.Contains(portSpec, ":") {
		portSpec = fmt.Sprintf("%s:%s", portSpec, portSpec)
	}
	if bindIP != "" {
		return fmt.Sprintf("%s:%s", bindIP, portSpec)
	}
	switch exposure {
	case "lan":
		return "0.0.0.0:" + portSpec
	case "localhost":
		return "127.0.0.1:" + portSpec
	default:
		return "127.0.0.1:" + portSpec
	}
}
