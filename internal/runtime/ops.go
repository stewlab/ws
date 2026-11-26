package runtime

import (
	"fmt"
	goRuntime "runtime"
	"strings"

	"ws/internal/runtimemod"
)

// Capability and operation negotiation lives here: the run/exec/volume
// paths consult the resolved runtime module's Definition instead of
// comparing engine names. The embedded spod engine is the one native
// runtime; it reports an empty capability set, and every native-only
// branch keys on the name "spod" (the single allowed hard-coded engine).

// isNativeRuntime reports whether the name selects the embedded engine.
func isNativeRuntime(name string) bool {
	return name == "spod"
}

// defFor resolves the Definition for a runtime module id without a HostInfo
// (InspectContainer/ImageExists-style call sites that only carry the name).
// Unknown ids fall back to the docker-dialect synthetic definition, which is
// also what historical behavior applied to unidentified custom binaries.
func defFor(name string) *runtimemod.Definition {
	if name == "" || isNativeRuntime(name) {
		return nil
	}
	if def, ok := runtimemod.Lookup(name); ok {
		return &def
	}
	def := runtimemod.SyntheticDocker(name)
	return &def
}

// hostGOOS selects which platform's capability overrides apply. It is the
// real GOOS in production; tests override it to assert another platform's
// negotiated argv without a runner for it.
var hostGOOS = goRuntime.GOOS

// capsFor returns the effective capability set for the host's runtime on
// this GOOS: base flags plus any [capabilities.<goos>] overrides.
func capsFor(h *HostInfo) runtimemod.CapabilitySet {
	if h == nil || isNativeRuntime(h.RuntimeName) {
		return runtimemod.CapabilitySet{}
	}
	if h.Def != nil {
		return h.Def.Capabilities.Effective(hostGOOS)
	}
	if def, ok := runtimemod.Lookup(h.RuntimeName); ok {
		return def.Capabilities.Effective(hostGOOS)
	}
	return runtimemod.SyntheticDocker(h.RuntimeBin).Capabilities.Effective(hostGOOS)
}

// unsupportedCapability is the single actionable error for a request the
// active runtime module cannot satisfy.
func unsupportedCapability(runtimeName, capability, fix string) error {
	return fmt.Errorf("runtime module %q does not support %s (%s); see `ws runtime list`",
		runtimeName, capability, fix)
}

// inspectContainerArgv builds the argv that inspects a container by name.
// External engines use the module's inspect_container op verbatim: the
// container-only subcommand matters because `podman inspect` (and docker's
// equivalent) falls through to image inspection when no container matches,
// which turns a missing container into a confusing template error.
func inspectContainerArgv(runtimeName, containerName string) []string {
	if isNativeRuntime(runtimeName) {
		return []string{"inspect", "--format", "{{.Status}}|{{.Entrypoint}}|{{.Image}}", containerName}
	}
	if def := defFor(runtimeName); def != nil {
		if argv, ok := def.Ops["inspect_container"]; ok {
			expanded := runtimemod.ExpandArgs(argv, map[string]string{"name": containerName})
			for _, a := range argv {
				if strings.Contains(a, "{name}") {
					return expanded
				}
			}
			return append(expanded, containerName)
		}
	}
	// Docker-dialect default (also the unidentified-binary fallback).
	return []string{"inspect", "--format", "{{.State.Status}}|{{.Config.Cmd}}|{{.Config.Image}}", containerName}
}

// imageExistsArgs builds the argv that tests an image reference's presence.
func imageExistsArgs(runtimeName, imageTag string) []string {
	if isNativeRuntime(runtimeName) {
		return []string{"inspect", "-t", "image", imageTag}
	}
	if def := defFor(runtimeName); def != nil {
		if argv, ok := def.Ops["image_exists"]; ok {
			return runtimemod.ExpandArgs(argv, map[string]string{"ref": imageTag})
		}
	}
	return []string{"image", "inspect", imageTag}
}

// defFragment returns a named [args] fragment from the host's runtime
// definition with placeholders expanded, or nil when absent. Load-time
// validation guarantees a fragment exists for every enabled capability.
func defFragment(h *HostInfo, fragment string, params map[string]string) []string {
	if h == nil || isNativeRuntime(h.RuntimeName) {
		return nil
	}
	def := h.Def
	if def == nil {
		def = defFor(h.RuntimeName)
	}
	if def == nil {
		return nil
	}
	argv, ok := def.Args[fragment]
	if !ok {
		return nil
	}
	return runtimemod.ExpandArgs(argv, params)
}

// CapsForHost exposes the effective capability set for a detected host so
// packages that cannot import this one's internals (or would create import
// cycles) can negotiate the same way.
func CapsForHost(h *HostInfo) runtimemod.CapabilitySet {
	return capsFor(h)
}

// CheckBindVisible exposes the shared-root bind preflight for read-only
// callers such as `ws doctor`.
func CheckBindVisible(hostPath string) error {
	return checkBindVisible(hostPath)
}
