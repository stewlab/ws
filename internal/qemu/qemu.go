package qemu

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"ws/internal/osinfo"
)

// hostGOARCH is a test seam so host-architecture detection can be exercised
// across platforms regardless of the runner architecture.
var hostGOARCH = runtime.GOARCH

// InstalledSysroot describes an extracted foreign-architecture rootfs under
// ~/.local/share/ws/rootfs.
type InstalledSysroot struct {
	OS    string
	Arch  string
	Path  string
	Ready bool
}

// Supported foreign architectures and their QEMU static binary names
var qemuBinaryMap = map[string]string{
	"aarch64": "qemu-aarch64-static",
	"arm64":   "qemu-aarch64-static",
	"riscv64": "qemu-riscv64-static",
	"x86_64":  "qemu-x86_64-static",
	"amd64":   "qemu-x86_64-static",
	"armhf":   "qemu-arm-static",
	"s390x":   "qemu-s390x-static",
	"ppc64le": "qemu-ppc64le-static",
}

// NormalizeArch converts arch aliases (e.g. arm64 -> aarch64, amd64 -> x86_64)
// and resolves "native" or "" to the detected host architecture.
func NormalizeArch(arch string) string {
	arch = strings.ToLower(strings.TrimSpace(arch))
	switch arch {
	case "arm64", "aarch64":
		return "aarch64"
	case "amd64", "x86_64":
		return "x86_64"
	case "native", "":
		return NormalizeArch(hostGOARCH)
	default:
		return arch
	}
}

// HostArch returns the canonical ws architecture name for the running host
// (e.g. "x86_64" or "aarch64").
func HostArch() string {
	return NormalizeArch("native")
}

// NormalizeArchKeepNative converts arch aliases (arm64 -> aarch64, amd64 -> x86_64)
// while preserving "" (unset, for profile inheritance) and "native" (for
// host-portable saved configs).
func NormalizeArchKeepNative(arch string) string {
	arch = strings.ToLower(strings.TrimSpace(arch))
	switch arch {
	case "":
		return ""
	case "native":
		return "native"
	case "arm64", "aarch64":
		return "aarch64"
	case "amd64", "x86_64":
		return "x86_64"
	default:
		return arch
	}
}

// OCIArch maps an architecture name or alias to the standard OCI image
// platform architecture vocabulary (e.g. x86_64 -> amd64, aarch64 -> arm64).
func OCIArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	case "armhf", "armv7":
		return "arm/v7"
	case "x86", "386", "i386", "i686":
		return "386"
	case "riscv64":
		return "riscv64"
	case "ppc64le":
		return "ppc64le"
	case "s390x":
		return "s390x"
	case "native", "":
		return OCIArch(HostArch())
	default:
		return NormalizeArch(arch)
	}
}

// ForeignArches returns the primary target architectures foreign to hostArch.
func ForeignArches(hostArch string) []string {
	normHost := NormalizeArch(hostArch)
	primary := []string{"x86_64", "aarch64", "riscv64"}
	out := make([]string, 0, len(primary))
	for _, a := range primary {
		if a != normHost {
			out = append(out, a)
		}
	}
	return out
}

// QemuBinaryName returns the corresponding qemu-*-static binary name for a foreign architecture.
func QemuBinaryName(arch string) (string, error) {
	norm := NormalizeArch(arch)
	bin, ok := qemuBinaryMap[norm]
	if !ok {
		return "", fmt.Errorf("unsupported QEMU architecture: %s", arch)
	}
	return bin, nil
}

// SysrootRootDir returns the base directory holding extracted foreign root filesystems.
func SysrootRootDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "ws", "rootfs"), nil
}

// SysrootCacheDir returns the local cache directory for storing foreign root filesystems.
func SysrootCacheDir(osID, arch string) (string, error) {
	root, err := SysrootRootDir()
	if err != nil {
		return "", err
	}
	norm := NormalizeArch(arch)
	return filepath.Join(root, fmt.Sprintf("%s-%s", osID, norm)), nil
}

// DiscoverSysroots scans SysrootRootDir for installed foreign-architecture
// rootfs directories (<os>-<arch>) sorted deterministically by (OS, Arch).
func DiscoverSysroots() ([]InstalledSysroot, error) {
	root, err := SysrootRootDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []InstalledSysroot
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		idx := strings.LastIndex(name, "-")
		if idx <= 0 || idx >= len(name)-1 {
			continue
		}
		osID := name[:idx]
		arch := name[idx+1:]
		fullPath := filepath.Join(root, name)
		out = append(out, InstalledSysroot{
			OS:    osID,
			Arch:  arch,
			Path:  fullPath,
			Ready: SysrootExists(fullPath),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OS != out[j].OS {
			return out[i].OS < out[j].OS
		}
		return out[i].Arch < out[j].Arch
	})
	return out, nil
}

// SysrootExists verifies whether the sysroot directory exists and contains a basic rootfs layout.
func SysrootExists(sysrootDir string) bool {
	sh1 := filepath.Join(sysrootDir, "bin", "sh")
	sh2 := filepath.Join(sysrootDir, "usr", "bin", "sh")
	if _, err := os.Stat(sh1); err == nil {
		return true
	}
	if _, err := os.Stat(sh2); err == nil {
		return true
	}
	return false
}

// SetupForeignSysroot pulls the foreign base image and extracts its rootfs using the configured container engine.
func SetupForeignSysroot(runtimeBin string, platformFlags []string, osID, arch, targetDir string) error {
	d, err := osinfo.Get(osID)
	if err != nil {
		return err
	}
	normArch := NormalizeArch(arch)
	if len(platformFlags) == 0 {
		platformFlags = []string{"--platform", "linux/" + OCIArch(normArch)}
	}

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return fmt.Errorf("creating sysroot dir: %w", err)
	}

	fmt.Printf("[ws/qemu] Pulling foreign %s image (%s) rootlessly for arch %s...\n", d.Name, d.BaseImage, normArch)
	pullArgs := append(append([]string{"pull"}, platformFlags...), d.BaseImage)
	pullCmd := exec.Command(runtimeBin, pullArgs...)
	pullCmd.Stdout = os.Stdout
	pullCmd.Stderr = os.Stderr
	if err := pullCmd.Run(); err != nil {
		return fmt.Errorf("pulling foreign image %s: %w", d.BaseImage, err)
	}

	fmt.Printf("[ws/qemu] Creating temporary container to export rootfs...\n")
	createArgs := append(append([]string{"create"}, platformFlags...), d.BaseImage)
	createCmd := exec.Command(runtimeBin, createArgs...)
	out, err := createCmd.Output()
	if err != nil {
		return fmt.Errorf("creating container: %w", err)
	}
	containerID := strings.TrimSpace(string(out))
	defer func() {
		_ = exec.Command(runtimeBin, "rm", "-f", containerID).Run()
	}()

	fmt.Printf("[ws/qemu] Exporting rootfs into %s...\n", targetDir)
	exportCmd := exec.Command(runtimeBin, "export", containerID)
	tarCmd := exec.Command("tar", "-x", "-C", targetDir)

	pipe, err := exportCmd.StdoutPipe()
	if err != nil {
		return err
	}
	tarCmd.Stdin = pipe
	tarCmd.Stdout = os.Stdout
	tarCmd.Stderr = os.Stderr

	if err := exportCmd.Start(); err != nil {
		return fmt.Errorf("export start: %w", err)
	}
	if err := tarCmd.Start(); err != nil {
		return fmt.Errorf("tar start: %w", err)
	}

	if err := exportCmd.Wait(); err != nil {
		return fmt.Errorf("export wait: %w", err)
	}
	if err := tarCmd.Wait(); err != nil {
		return fmt.Errorf("tar wait: %w", err)
	}

	fmt.Printf("[ws/qemu] Foreign sysroot successfully initialized at %s\n", targetDir)
	return nil
}
