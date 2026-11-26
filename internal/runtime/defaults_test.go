package runtime

import (
	"testing"

	"ws/internal/config"
	"ws/internal/runtimemod"
)

// TestDefaultsMatrix locks the platform defaults matrix from the
// plugin-architecture epic (section 7): the linux baseline and the darwin
// overlay resolve to the documented values, and Linux behavior is
// byte-stable with pre-epic defaults.
func TestDefaultsMatrix(t *testing.T) {
	cfg := config.DefaultConfig()
	if cfg.Defaults.OS != "ubuntu" || cfg.Defaults.Runtime != "auto" || cfg.Defaults.HomeMode != "isolated" ||
		cfg.Defaults.NetworkMode != "host" || cfg.Defaults.ShmSize != "2g" || cfg.Defaults.PidsLimit != 8192 ||
		cfg.VolumeHelperImage != config.DefaultVolumeHelperImage {
		t.Fatalf("linux baseline defaults drifted: %+v", cfg.Defaults)
	}

	def, ok := runtimemod.Lookup("podman")
	if !ok {
		t.Fatal("podman module must be discoverable")
	}
	linux := def.Capabilities.Effective("linux")
	if !linux.Bool("keep_id") || !linux.Bool("mount_opts") || !linux.Bool("nvidia_cdi") {
		t.Fatalf("linux podman capabilities drifted: %v", linux.Flags)
	}
	darwin := def.Capabilities.Effective("darwin")
	if !darwin.Bool("keep_id") {
		t.Fatal("darwin podman must use the same keep-id root-start flow as linux " +
			"(VERIFY(w3) resolved: the old --user fallback made podman inject the VM's passwd entry, which silently skipped provisioning)")
	}
	if !darwin.Bool("port_publish") {
		t.Fatal("darwin podman must keep the verified capability set")
	}
	apple, ok := runtimemod.Lookup("apple-container")
	if !ok {
		t.Fatal("apple-container module must ship")
	}
	acaps := apple.Capabilities.Effective("darwin")
	if acaps.Bool("build") {
		t.Fatal("apple-container build capability must stay false until W3 verifies (OQ5 A: pull-only)")
	}
	if apple.AutoPriority != 200 {
		t.Fatal("apple-container must probe last on darwin (OQ2)")
	}
	dockerDef, _ := runtimemod.Lookup("docker")
	if dockerDef.Capabilities.Effective("darwin").Bool("nested_unmask") {
		t.Fatal("docker must not claim the nested_unmask capability")
	}
}
