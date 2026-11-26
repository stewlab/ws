package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	goRuntime "runtime"
	"sort"
	"strings"
	"time"

	"ws/internal/runtimemod"
)

// HostInfo gathers detected host hardware, devices, and user identities.
type HostInfo struct {
	UID           string
	GID           string
	Username      string
	HomeDir       string
	XdgRuntimeDir string
	RuntimeBin    string
	// RuntimeName is the runtime module id ("podman", "docker", ...) or
	// "spod" for the embedded native engine. Capabilities come from Def,
	// never from comparing this name.
	RuntimeName string
	// Def is the resolved runtime module definition; nil only for the
	// native spod engine.
	Def               *runtimemod.Definition
	HasDRI            bool
	HasAudioDev       bool
	HasPulseSocket    bool
	HasPipewireSocket bool
	HasWayland        bool
	HasBusSocket      bool
	// X11: HasX11Socket is a bind-mountable host X11 socket directory
	// (Linux hosts); HasX11Display is a DISPLAY the host session exports.
	// X11Installed reports a usable X server stack at all — on darwin that
	// is XQuartz, which stays "installed but dormant" until the post-install
	// logout launches its launchd agents (see guiDisplayHints).
	HasX11Socket   bool
	HasX11Display  bool
	X11Installed   bool
	HasKVM         bool
	HasFuse        bool
	HasTun         bool
	HasNvidiaCDI   bool
	HasNvidiaDevs  bool
	NvidiaDevices  []string
	NvidiaLibs     []string
	NvidiaICDs     []string
	HasEngineSock  bool
	EngineSockPath string
	HasKrun        bool
	KrunBin        string
}

// DetectHost inspects the host system to determine available devices, sockets, and runtime configurations.
func DetectHost(preferredRuntime string) (*HostInfo, error) {
	return DetectHostIn("", preferredRuntime)
}

// DetectHostIn is DetectHost with workspace context: workspace-local runtime
// modules in .ws/runtimes participate in resolution.
func DetectHostIn(wsRoot, preferredRuntime string) (*HostInfo, error) {
	u, err := user.Current()
	if err != nil {
		return nil, fmt.Errorf("detecting current user: %w", err)
	}

	runtimeBin, runtimeName, def, err := Resolve(wsRoot, preferredRuntime)
	if err != nil {
		return nil, err
	}

	xdg := os.Getenv("XDG_RUNTIME_DIR")
	if xdg == "" {
		if goRuntime.GOOS == "linux" {
			xdg = fmt.Sprintf("/run/user/%s", u.Uid)
		} else if tmp := os.TempDir(); tmp != "" {
			xdg = tmp
		}
	}

	info := &HostInfo{
		UID:           u.Uid,
		GID:           u.Gid,
		Username:      u.Username,
		HomeDir:       u.HomeDir,
		XdgRuntimeDir: xdg,
		RuntimeBin:    runtimeBin,
		RuntimeName:   runtimeName,
		Def:           def,
	}

	// Devices
	info.HasDRI = dirExists("/dev/dri")
	info.HasAudioDev = dirExists("/dev/snd")
	info.HasKVM = fileExists("/dev/kvm")
	info.HasFuse = fileExists("/dev/fuse")
	info.HasTun = fileExists("/dev/net/tun")

	// MicroVM runtime detection (krun / libkrun)
	if krunPath, kErr := exec.LookPath("krun"); kErr == nil {
		info.HasKrun = true
		info.KrunBin = krunPath
	} else if fileExists("/usr/bin/krun") {
		info.HasKrun = true
		info.KrunBin = "/usr/bin/krun"
	}

	// Sockets
	info.HasPulseSocket = fileExists(filepath.Join(xdg, "pulse", "native"))
	info.HasPipewireSocket = fileExists(filepath.Join(xdg, "pipewire-0"))
	wl := os.Getenv("WAYLAND_DISPLAY")
	info.HasWayland = fileExists(filepath.Join(xdg, "wayland-0")) ||
		fileExists(filepath.Join(xdg, "wayland-1")) ||
		(wl != "" && fileExists(filepath.Join(xdg, wl)))
	info.HasBusSocket = fileExists(filepath.Join(xdg, "bus"))

	// X11 (see HostInfo field docs): macOS uses XQuartz over TCP — no
	// socket mount crosses the VM boundary (XQuartz does create
	// /tmp/.X11-unix locally, so darwin must never report the socket as
	// bind-mountable), and a bare DISPLAY env var is only exported after
	// XQuartz's launchd agents run (post-install logout).
	info.HasX11Socket = goRuntime.GOOS != "darwin" && dirExists("/tmp/.X11-unix")
	info.HasX11Display = os.Getenv("DISPLAY") != ""
	if goRuntime.GOOS == "darwin" {
		info.X11Installed = fileExists("/opt/X11/bin/Xquartz") ||
			dirExists("/Applications/Utilities/XQuartz.app")
	} else {
		info.X11Installed = info.HasX11Socket || info.HasX11Display
	}

	// NVIDIA detection
	info.HasNvidiaCDI = checkNvidiaCDI(runtimeBin)
	info.HasNvidiaDevs = fileExists("/dev/nvidiactl") || fileExists("/dev/nvidia0")
	if info.HasNvidiaDevs {
		info.NvidiaLibs = findNvidiaLibs()
		info.NvidiaICDs = findNvidiaICDs()
		for _, dev := range []string{"/dev/nvidiactl", "/dev/nvidia0", "/dev/nvidia-modeset", "/dev/nvidia-uvm", "/dev/nvidia-uvm-tools"} {
			if fileExists(dev) {
				info.NvidiaDevices = append(info.NvidiaDevices, dev)
			}
		}
	}

	// Shared Podman socket
	engineSock := filepath.Join(xdg, "podman", "podman.sock")
	if fileExists(engineSock) {
		info.HasEngineSock = true
		info.EngineSockPath = engineSock
	}

	return info, nil
}

// Preference preserves a selected runtime when a custom executable overrides
// its binary. Names are runtime module ids (or "spod"/"auto"); a binary
// already carrying a "<id>:" prefix is returned untouched.
func Preference(name, binary string) string {
	if binary == "" {
		return name
	}
	if strings.HasPrefix(binary, "auto:") || strings.HasPrefix(binary, "spod:") {
		return binary
	}
	for _, id := range runtimemod.KnownIDs() {
		if strings.HasPrefix(binary, id+":") {
			return binary
		}
	}
	switch name {
	case "spod":
		return name + ":" + binary
	case "auto":
		return "auto:" + binary
	default:
		if _, known := runtimemod.Lookup(name); known {
			return name + ":" + binary
		}
		return "auto:" + binary
	}
}

// Resolve maps a runtime preference (config value, flag, or env) to the
// binary, runtime module id, and definition to drive. Native spod (the
// embedded engine) yields a nil Definition.
func Resolve(wsRoot, preferred string) (string, string, *runtimemod.Definition, error) {
	if preferred == "" || preferred == "auto" {
		if envBin := os.Getenv("WS_RUNTIME_BIN"); envBin != "" {
			preferred = Preference(os.Getenv("WS_RUNTIME"), envBin)
		} else if envRt := os.Getenv("WS_RUNTIME"); envRt != "" {
			preferred = envRt
		}
	}

	if preferred == "auto" {
		preferred = ""
	}

	// 1. Legacy "<id>:<path>" syntax: module id plus explicit binary path.
	//    Still honored (with a deprecation nudge); runtime = "<id>" plus
	//    runtime_bin is the canonical form.
	if strings.Contains(preferred, ":") {
		parts := strings.SplitN(preferred, ":", 2)
		id := strings.ToLower(parts[0])
		if id == "spod" {
			// External spod via explicit path keeps its native identity.
			targetPath := expandHome(parts[1])
			path, err := exec.LookPath(targetPath)
			if err != nil {
				return "", "", nil, fmt.Errorf("custom runtime binary specified with runtime %q not found: %s", id, targetPath)
			}
			return path, id, nil, nil
		}
		if id != "auto" {
			if def, known := runtimemod.Lookup(id); known {
				targetPath := expandHome(parts[1])
				path, err := exec.LookPath(targetPath)
				if err != nil {
					return "", "", nil, fmt.Errorf("custom runtime binary specified with runtime %q not found: %s", id, targetPath)
				}
				return path, id, &def, nil
			}
		}
	}

	// 2. A path to a binary: identify the owning module by name and version
	//    probe; unidentified binaries get the docker-dialect synthetic
	//    definition (the documented historical default).
	if preferred != "spod" && (strings.ContainsAny(preferred, `/\`) || fileExists(preferred)) {
		absPath, err := exec.LookPath(expandHome(preferred))
		if err != nil {
			return "", "", nil, fmt.Errorf("custom runtime binary unavailable: %s: %w", preferred, err)
		}
		id := runtimemod.SniffBinary(absPath)
		if id == "spod" {
			return absPath, id, nil, nil
		}
		if id == "" {
			def := runtimemod.SyntheticDocker(absPath)
			return absPath, def.ID, &def, nil
		}
		def, _ := runtimemod.Lookup(id)
		return absPath, id, &def, nil
	}

	if preferred == "spod" {
		return resolveNative("spod")
	}

	// 3. An explicit module id (or an unavailable one).
	if preferred != "" {
		if def, known := runtimemod.Lookup(preferred); known {
			path, ok := runtimemod.ResolveBinaryPath(def)
			if !ok {
				return "", "", nil, fmt.Errorf("requested runtime %q is unavailable; install it or select auto", preferred)
			}
			return path, preferred, &def, nil
		}
		return "", "", nil, fmt.Errorf("runtime %q is not a runtime module (discovered: %s); see `ws runtime list`", preferred, strings.Join(runtimemod.KnownIDs(), ", "))
	}

	// 4. Auto: the native engine first where it can run, then discovered
	//    modules by auto_priority among those built for this platform with
	//    a binary on PATH.
	if NativeSpodSupported {
		if bin, name, def, err := resolveNative("spod"); err == nil {
			return bin, name, def, nil
		}
	}
	defs, dErr := runtimemod.Discover(wsRoot)
	if dErr != nil {
		return "", "", nil, dErr
	}
	type candidate struct {
		id  string
		def runtimemod.Definition
	}
	var cands []candidate
	for id, def := range defs {
		if !def.SupportsPlatform(goRuntime.GOOS) {
			continue
		}
		cands = append(cands, candidate{id, def})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].def.AutoPriority != cands[j].def.AutoPriority {
			return cands[i].def.AutoPriority < cands[j].def.AutoPriority
		}
		return cands[i].id < cands[j].id
	})
	var probed []string
	for _, c := range cands {
		if path, ok := runtimemod.ResolveBinaryPath(c.def); ok {
			def := c.def
			return path, c.id, &def, nil
		}
		probed = append(probed, c.id)
	}
	return "", "", nil, fmt.Errorf("no container runtime found on %s (checked: %s); see `ws runtime list`", goRuntime.GOOS, strings.Join(probed, ", "))
}

// NativeSpodSupported reports whether the embedded engine can run on
// this platform. Production derives it from GOOS; tests flip it to
// reproduce non-Linux resolution behavior while running on Linux (where
// the auto path would otherwise always select the test binary itself).
var NativeSpodSupported = goRuntime.GOOS == "linux"

// resolveNative selects the embedded spod engine: ws re-execs itself.
func resolveNative(id string) (string, string, *runtimemod.Definition, error) {
	if id == "spod" && !NativeSpodSupported {
		return "", "", nil, fmt.Errorf("the embedded spod engine requires Linux kernel namespaces (running on %s/%s); select a runtime module with `ws runtime list`", goRuntime.GOOS, goRuntime.GOARCH)
	}
	self, err := os.Executable()
	if err == nil && self != "" {
		return self, id, nil, nil
	}
	return os.Args[0], id, nil, nil
}

// expandHome expands a leading ~ using the user's home directory.
func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dirExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func checkNvidiaCDI(runtimeBin string) bool {
	if !isSelfBinary(runtimeBin) {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		out, err := exec.CommandContext(ctx, runtimeBin, "info", "--format", "{{.Host.Security.CDI}}").Output()
		if err == nil && len(out) > 0 && string(out) != "<nil>\n" {
			return true
		}
	}
	for _, p := range []string{"/etc/cdi/nvidia.yaml", "/var/run/cdi/nvidia.yaml"} {
		if fileExists(p) {
			return true
		}
	}
	return false
}

func gnuMultiarchDir(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64-linux-gnu"
	case "arm64":
		return "aarch64-linux-gnu"
	case "riscv64":
		return "riscv64-linux-gnu"
	case "ppc64le":
		return "powerpc64le-linux-gnu"
	case "s390x":
		return "s390x-linux-gnu"
	default:
		return ""
	}
}

func findNvidiaLibs() []string {
	var found []string
	search := []string{
		"/usr/lib/libGLX_nvidia.so.0",
		"/usr/lib/libnvidia-glcore.so",
		"/usr/lib/libnvidia-tls.so",
		"/usr/lib64/libGLX_nvidia.so.0",
	}
	if dir := gnuMultiarchDir(goRuntime.GOARCH); dir != "" {
		search = append(search, filepath.Join("/usr/lib", dir, "libGLX_nvidia.so.0"))
	}
	for _, p := range search {
		if fileExists(p) {
			found = append(found, p)
		}
	}
	return found
}

func findNvidiaICDs() []string {
	var found []string
	search := []string{
		"/usr/share/vulkan/icd.d/nvidia_icd.json",
		"/etc/vulkan/icd.d/nvidia_icd.json",
	}
	for _, p := range search {
		if fileExists(p) {
			found = append(found, p)
		}
	}
	return found
}
