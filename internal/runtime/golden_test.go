package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	goRuntime "runtime"
	"testing"

	"ws/internal/config"
)

// goosName pins the platform tag for golden file selection.
var goosName = goRuntime.GOOS

// The golden files in testdata/golden lock the argv produced by the arg
// builders before the capability-negotiation refactor. They were captured
// from UNMODIFIED main and must stay byte-identical after the refactor,
// except where a card documents a deliberate behavior change.
//
// Regenerate with: WS_GOLDEN_UPDATE=1 go test ./internal/runtime -run TestGoldenArgv

const goldenEnvVar = "WS_GOLDEN_UPDATE"

// goldenHost returns a deterministic HostInfo for one runtime name.
func goldenHost(t *testing.T, name, bin string) *HostInfo {
	t.Helper()
	h := &HostInfo{
		UID:           "1000",
		GID:           "1000",
		Username:      "dev",
		HomeDir:       "/home/dev",
		XdgRuntimeDir: "/run/user/1000",
		RuntimeBin:    bin,
		RuntimeName:   name,
	}
	if name == "spod" {
		// The embedded engine resolves to the running binary; the test
		// binary itself keeps the self-binary bind skipped (.test suffix).
		self, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable: %v", err)
		}
		h.RuntimeBin = self
	}
	return h
}

// goldenProfile returns a fixed profile; opts mutate selected fields per case.
func goldenProfile(mutate func(*config.ResolvedProfile)) *config.ResolvedProfile {
	p := &config.ResolvedProfile{
		Name:          "default",
		OS:            "arch",
		Arch:          "native",
		Runtime:       "podman",
		GuiMode:       "none",
		HomeMode:      "isolated",
		NetworkMode:   "host",
		ShareRuntime:  "minimal",
		ShmSize:       "2g",
		PidsLimit:     8192,
		ContainerName: "ws-proj",
		ImageName:     "ws-proj:latest",
		Terminal:      "kitty",
		Shell:         "/usr/bin/fish",
		Sandbox:       "standard",
		Exposure:      "localhost",
		Hardware:      config.HardwareConfig{GPU: true, Audio: true, KVM: true},
	}
	if mutate != nil {
		mutate(p)
	}
	return p
}

func goldenRunContext(h *HostInfo, p *config.ResolvedProfile) *RunContext {
	return &RunContext{
		WorkspaceRoot: "/home/dev/proj",
		Profile:       p,
		Host:          h,
		ImageTag:      p.ImageName,
	}
}

// recordArgs stores a case's argv, or the actionable error the capability
// negotiation produced (stored as a single "ERROR: ..." entry so the golden
// file locks error TEXT as well as argv).
func recordArgs(cases map[string][]string, name string, ctx *RunContext) {
	args, err := BuildRunArgs(ctx)
	if err != nil {
		cases[name] = []string{"ERROR: " + err.Error()}
		return
	}
	cases[name] = args
}

// goldenCases builds every argv case. Names must stay stable: they are the
// keys in the committed golden JSON.
func goldenCases(t *testing.T) map[string][]string {
	t.Helper()
	cases := map[string][]string{}

	for _, name := range []string{"podman", "docker", "nerdctl", "spod"} {
		bin := "/usr/bin/" + name
		h := goldenHost(t, name, bin)
		recordArgs(cases, "runargs-"+name+"-defaults", goldenRunContext(h, goldenProfile(nil)))

		hNested := goldenHost(t, name, bin)
		pNested := goldenProfile(func(p *config.ResolvedProfile) { p.NestedContainerMode = "nested" })
		recordArgs(cases, "runargs-"+name+"-nested", goldenRunContext(hNested, pNested))

		// Foreign-arch profiles pin --platform. riscv64 is foreign on every
		// realistic dev host, so this golden is deterministic wherever the
		// suite runs; the emulated run also drops seccomp (runsEmulated).
		hForeign := goldenHost(t, name, bin)
		recordArgs(cases, "runargs-"+name+"-foreign-arch", goldenRunContext(hForeign,
			goldenProfile(func(p *config.ResolvedProfile) { p.Arch = "riscv64" })))

		hPorts := goldenHost(t, name, bin)
		pPorts := goldenProfile(func(p *config.ResolvedProfile) {
			p.NetworkMode = "private"
			p.Ports = []string{"8080:80", "5432"}
		})
		recordArgs(cases, "runargs-"+name+"-ports", goldenRunContext(hPorts, pPorts))

		hGui := goldenHost(t, name, bin)
		pGui := goldenProfile(func(p *config.ResolvedProfile) {
			p.GuiMode = "sway"
		})
		guiCtx := goldenRunContext(hGui, pGui)
		guiCtx.ShellOnly = true
		recordArgs(cases, "runargs-"+name+"-gui-shellonly", guiCtx)

		// X11 modes: unix-socket passthrough on hosts with a bindable X
		// socket (Linux) vs TCP to the engine display host on VM-backed
		// hosts (macOS/XQuartz). Host fields and DISPLAY are set explicitly
		// so argv is platform-independent; DISPLAY ":1.0" also locks the
		// display-number/screen parsing.
		hX11Socket := goldenHost(t, name, bin)
		hX11Socket.HasX11Socket = true
		t.Setenv("DISPLAY", ":1.0")
		recordArgs(cases, "runargs-"+name+"-x11-socket", goldenRunContext(hX11Socket,
			goldenProfile(func(p *config.ResolvedProfile) { p.GuiMode = "x11" })))

		hX11TCP := goldenHost(t, name, bin)
		t.Setenv("DISPLAY", "")
		recordArgs(cases, "runargs-"+name+"-x11-tcp", goldenRunContext(hX11TCP,
			goldenProfile(func(p *config.ResolvedProfile) { p.GuiMode = "x11" })))

		// direct with neither Wayland nor X socket (the macOS shape) also
		// reaches the host X server over TCP.
		hDirectTCP := goldenHost(t, name, bin)
		recordArgs(cases, "runargs-"+name+"-direct-tcp", goldenRunContext(hDirectTCP,
			goldenProfile(func(p *config.ResolvedProfile) { p.GuiMode = "direct" })))

		cases["execargs-"+name] = BuildExecArgs(h.RuntimeBin, name, "ws-proj", "1000:1000", "/workspace", true, []string{"FOO=bar"}, []string{"sh", "-lc", "echo hi"})
	}

	cases["imageargs"] = BuildImageArgs("/ws/container/os/arch/Containerfile", "/ws/container/os/arch", "ws-proj:latest", []string{"--build-arg", "SPOD_REF=v0.4.0"})
	cases["imageargs-platform"] = append([]string{"build"},
		PlatformBuildArgs(goldenHost(t, "podman", "/usr/bin/podman"),
			goldenProfile(func(p *config.ResolvedProfile) { p.Arch = "riscv64" }))...)
	cases["portspec-container-only"] = []string{FormatPortSpec("3084", "localhost", "")}
	cases["portspec-full-lan"] = []string{FormatPortSpec("3084:3084", "lan", "")}
	cases["portspec-bindip"] = []string{FormatPortSpec("8080:80", "localhost", "192.168.1.10")}

	// Sandbox negotiation errors (fmt.Sprintf'd messages, not argv).
	errStrictSpod := ValidateSandboxSupport(goldenHost(t, "spod", os.Getenv("_")), "strict")
	if errStrictSpod != nil {
		cases["sandbox-strict-spod-error"] = []string{errStrictSpod.Error()}
	}
	errMicrovmDocker := ValidateSandboxSupport(goldenHost(t, "docker", "/usr/bin/docker"), "microvm")
	if errMicrovmDocker != nil {
		cases["sandbox-microvm-docker-error"] = []string{errMicrovmDocker.Error()}
	}
	return cases
}

func TestGoldenArgv(t *testing.T) {
	// Env-dependent inputs must be pinned so goldens are reproducible.
	t.Setenv("TERM", "")
	t.Setenv("COLORTERM", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")

	// Pin the environment-sensitive localtime probe so goldens are
	// identical on hosts and CI containers that differ in /etc/localtime.
	oldStat := localtimeExists
	localtimeExists = func() bool { return true }
	t.Cleanup(func() { localtimeExists = oldStat })

	cases := goldenCases(t)
	// One golden file per GOOS: darwin rows differ deliberately (user
	// mapping fallback instead of keep-id, no /etc/localtime bind). The
	// darwin CI job seeds its file on first run and locks it afterwards.
	goldenPath := filepath.Join("testdata", "golden", "argv."+goosName+".json")

	_, statErr := os.Stat(goldenPath)
	seeding := statErr != nil && os.IsNotExist(statErr)
	if os.Getenv(goldenEnvVar) != "" || seeding {
		data, err := json.MarshalIndent(cases, "", "  ")
		if err != nil {
			t.Fatalf("marshal goldens: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, append(data, '\n'), 0644); err != nil {
			t.Fatalf("write goldens: %v", err)
		}
		t.Logf("goldens written to %s", goldenPath)
		return
	}

	data, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read goldens (run with %s=1 to capture): %v", goldenEnvVar, err)
	}
	var want map[string][]string
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatalf("parse goldens: %v", err)
	}
	for name, expected := range want {
		got, ok := cases[name]
		if !ok {
			t.Errorf("golden case %q is no longer produced; remove it from the golden file deliberately", name)
			continue
		}
		if jsonEqual(expected, got) != nil {
			t.Errorf("argv drift in %q:\n  golden: %v\n  actual: %v", name, expected, got)
		}
	}
	for name := range cases {
		if _, ok := want[name]; !ok {
			t.Errorf("case %q has no golden entry; re-capture with %s=1 after reviewing the change", name, goldenEnvVar)
		}
	}
}

func jsonEqual(a, b []string) error {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	if string(ab) != string(bb) {
		return os.ErrInvalid
	}
	return nil
}
