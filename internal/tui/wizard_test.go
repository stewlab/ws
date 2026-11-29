package tui

import (
	"os"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"strings"
	"testing"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/qemu"
)

func TestEffectiveRuntime(t *testing.T) {
	// Auto resolves to the embedded engine only where it can run; the
	// expectation is platform-honest so the suite passes everywhere.
	autoWant := "auto"
	if goruntime.GOOS == "linux" {
		autoWant = "spod"
	}
	if got := effectiveRuntime("auto"); got != autoWant {
		t.Fatalf("auto: got %q, want %q", got, autoWant)
	}
	if got := effectiveRuntime(""); got != autoWant {
		t.Fatalf("empty: got %q, want %q", got, autoWant)
	}
	if got := effectiveRuntime("podman"); got != "podman" {
		t.Fatalf("explicit podman: got %q", got)
	}
}

func TestConstrainToRuntimeForSpod(t *testing.T) {
	arch, network, podman := "aarch64", "private", "nested"
	constrainToRuntime("spod", &arch, &network, &podman, "x86_64")
	if arch != "native" || network != "host" || podman != "off" {
		t.Fatalf("spod constraints: arch=%q network=%q podman=%q", arch, network, podman)
	}

	arch, network, podman = "aarch64", "private", "nested"
	constrainToRuntime("podman", &arch, &network, &podman, "x86_64")
	if arch != "aarch64" || network != "private" || podman != "nested" {
		t.Fatalf("podman answers must be untouched: %q %q %q", arch, network, podman)
	}
}

func TestRunWizardSavesNestedContainerMode(t *testing.T) {
	for _, mode := range []string{"nested", "shared", "off"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			err := RunWizard(dir, WizardFlags{Dir: dir, Runtime: "podman", NestedContainers: mode, Yes: true})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, ".ws", "config.toml")
			cfg, err := config.Load(path, dir)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Defaults.NestedContainerMode != mode {
				t.Fatalf("wizard saved mode %q, want %q", cfg.Defaults.NestedContainerMode, mode)
			}
			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(saved), "nested_container_mode") || strings.Contains(string(saved), "podman_mode") {
				t.Fatalf("wizard must save only canonical mode: %s", saved)
			}
		})
	}
}

func TestRunWizardPreservesInvalidExistingConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	wsDir := filepath.Join(dir, ".ws")
	if err := os.Mkdir(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(wsDir, "config.toml")
	content := "[defaults]\npodman_mode = 'invalid'\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RunWizard(dir, WizardFlags{Dir: dir, Runtime: "podman", Yes: true}); err == nil {
		t.Fatal("wizard accepted invalid existing config")
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != content {
		t.Fatalf("wizard changed invalid config: %s", saved)
	}
}

func TestFlagSetValidation(t *testing.T) {
	if err := allowed.validate("runtime", "spod"); err != nil {
		t.Fatalf("valid runtime rejected: %v", err)
	}
	if err := allowed.validate("runtime", ""); err != nil {
		t.Fatalf("empty value must pass: %v", err)
	}
	if err := allowed.validate("os", "gentoo"); err == nil {
		t.Fatal("invalid os accepted")
	}
	if err := allowed.validate("network", "host"); err != nil {
		t.Fatalf("valid network rejected: %v", err)
	}
}

func TestExpandDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	got, err := expandDir("~")
	if err != nil || got != home {
		t.Fatalf("tilde expansion: got %q, want %q (%v)", got, home, err)
	}
	wd, _ := os.Getwd()
	got, err = expandDir("sub/dir")
	if err != nil || got != filepath.Join(wd, "sub", "dir") {
		t.Fatalf("relative expansion: got %q (%v)", got, err)
	}
	if _, err := expandDir(""); err == nil {
		t.Fatal("empty directory accepted")
	}
}

func TestRunWizardPerOSDefaults(t *testing.T) {
	hostArch := qemu.NormalizeArch("native")
	for _, osID := range []string{"arch", "ubuntu", "fedora", "alpine", "freebsd"} {
		t.Run(osID, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			// Ask for sway explicitly: OSes without a compositor must
			// coerce to a mode the image can run rather than save it.
			err := RunWizard(dir, WizardFlags{Dir: dir, OS: osID, Runtime: "spod", Gui: "sway", Yes: true})
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(filepath.Join(dir, ".ws", "config.toml"), dir)
			if err != nil {
				t.Fatal(err)
			}
			d, err := osinfo.Get(osID)
			if err != nil {
				t.Fatal(err)
			}
			if !d.SupportsGuiMode(cfg.Defaults.GuiMode) {
				t.Errorf("saved gui_mode %q is not runnable on %s", cfg.Defaults.GuiMode, osID)
			}
			if cfg.Defaults.Shell != d.DefaultShell {
				t.Errorf("saved shell %q, want the %s default %q", cfg.Defaults.Shell, osID, d.DefaultShell)
			}
			if cfg.Defaults.NestedContainerMode != "off" {
				t.Errorf("spod must force nested off, got %q", cfg.Defaults.NestedContainerMode)
			}
			if cfg.Defaults.Arch != "native" {
				t.Errorf("spod must save portable arch = native, got %q", cfg.Defaults.Arch)
			}
			prof, err := cfg.Resolve("default")
			if err != nil {
				t.Fatal(err)
			}
			if prof.Arch != hostArch {
				t.Errorf("resolved spod arch = %q, want host arch %q", prof.Arch, hostArch)
			}
		})
	}
}

func TestArchOptionsForBothHosts(t *testing.T) {
	ubuntu, err := osinfo.Get("ubuntu")
	if err != nil {
		t.Fatalf("osinfo.Get(ubuntu): %v", err)
	}

	optsX86 := archOptions(ubuntu, "x86_64")
	var valsX86 []string
	for _, o := range optsX86 {
		valsX86 = append(valsX86, o.Value)
	}
	wantX86 := []string{"native", "aarch64", "riscv64"}
	if !reflect.DeepEqual(valsX86, wantX86) {
		t.Errorf("archOptions(ubuntu, x86_64) = %v, want %v", valsX86, wantX86)
	}

	optsARM := archOptions(ubuntu, "aarch64")
	var valsARM []string
	for _, o := range optsARM {
		valsARM = append(valsARM, o.Value)
	}
	wantARM := []string{"native", "x86_64", "riscv64"}
	if !reflect.DeepEqual(valsARM, wantARM) {
		t.Errorf("archOptions(ubuntu, aarch64) = %v, want %v", valsARM, wantARM)
	}
}

func TestRunWizardCoercesUnportableAnswers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	// alpine has no labwc packages and no setcap'd mapping helpers; the
	// wizard must land on working values even when flags ask otherwise.
	if err := RunWizard(dir, WizardFlags{Dir: dir, OS: "alpine", Runtime: "podman", Gui: "labwc", NestedContainers: "nested", Yes: true}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(dir, ".ws", "config.toml"), dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Defaults.GuiMode == "labwc" {
		t.Error("alpine cannot run labwc; wizard saved it anyway")
	}
	if cfg.Defaults.NestedContainerMode != "off" {
		t.Errorf("alpine cannot nest containers; wizard saved %q", cfg.Defaults.NestedContainerMode)
	}
}

func TestDefaultNetworkMode(t *testing.T) {
	if got := DefaultNetworkMode("spod"); got != "host" {
		t.Fatalf("spod: got %q, want host (the engine supports host networking only)", got)
	}
	if got := DefaultNetworkMode("podman"); got != "private" {
		t.Fatalf("podman: got %q, want private", got)
	}
	// auto resolves to the embedded engine only where it can run; the
	// expectation is platform-honest so the suite passes everywhere.
	autoWant := "private"
	if goruntime.GOOS == "linux" {
		autoWant = "host"
	}
	if got := DefaultNetworkMode("auto"); got != autoWant {
		t.Fatalf("auto: got %q, want %q", got, autoWant)
	}
}

// TestSeedNetworkChoice locks the seed precedence for the wizard's network
// answer: an explicit flag, then a saved config's value, then the chosen
// runtime's default.
func TestSeedNetworkChoice(t *testing.T) {
	if got := seedNetworkChoice("host", "private", "podman"); got != "host" {
		t.Fatalf("the flag must win: got %q", got)
	}
	if got := seedNetworkChoice("", "private", "spod"); got != "private" {
		t.Fatalf("a saved config keeps its value: got %q", got)
	}
	if got := seedNetworkChoice("", "", "spod"); got != "host" {
		t.Fatalf("fresh spod default: got %q, want host", got)
	}
	if got := seedNetworkChoice("", "", "podman"); got != "private" {
		t.Fatalf("fresh podman default: got %q, want private", got)
	}
}

// TestRunWizardFreshNetworkDefault pins the end-to-end behavior: a fresh
// configuration on an external runtime defaults to private networking,
// while the embedded engine keeps host.
func TestRunWizardFreshNetworkDefault(t *testing.T) {
	for _, tc := range []struct{ runtime, want string }{
		{"podman", "private"},
		{"spod", "host"},
	} {
		dir := t.TempDir()
		t.Setenv("HOME", dir)
		if err := RunWizard(dir, WizardFlags{Dir: dir, OS: "ubuntu", Runtime: tc.runtime, Yes: true}); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(filepath.Join(dir, ".ws", "config.toml"), dir)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Defaults.NetworkMode != tc.want {
			t.Errorf("runtime %s: network_mode = %q, want %q", tc.runtime, cfg.Defaults.NetworkMode, tc.want)
		}
	}
}
