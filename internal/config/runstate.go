package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// RunState records how a profile's container was last created, so a later
// run can tell whether the container still matches its configuration
// (mounts, environment, hardware, image recipe) or silently drifted.
type RunState struct {
	ContainerName string    `json:"container_name"`
	ImageTag      string    `json:"image_tag"`
	ImageInputs   string    `json:"image_inputs"`
	ContainerHash string    `json:"container_hash"`
	CreatedAt     time.Time `json:"created_at"`
}

// StatePath returns the per-workspace run-state file holding one RunState
// per profile.
func StatePath(workspaceRoot string) string {
	return filepath.Join(workspaceRoot, ".ws", "run-state.json")
}

// LoadState reads the workspace's run states; an absent file is an empty
// map, not an error.
func LoadState(workspaceRoot string) (map[string]RunState, error) {
	data, err := os.ReadFile(StatePath(workspaceRoot))
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]RunState{}, nil
		}
		return nil, err
	}
	var states map[string]RunState
	if err := json.Unmarshal(data, &states); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", StatePath(workspaceRoot), err)
	}
	return states, nil
}

// SaveState merges one profile's state into the workspace's run-state file.
func SaveState(workspaceRoot, profile string, state RunState) error {
	states, err := LoadState(workspaceRoot)
	if err != nil {
		return err
	}
	states[profile] = state
	if err := os.MkdirAll(filepath.Join(workspaceRoot, ".ws"), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(states, "", "  ")
	if err != nil {
		return err
	}
	return writeStateAtomic(StatePath(workspaceRoot), data)
}

// DeleteState drops one profile's state, keeping the rest.
func DeleteState(workspaceRoot, profile string) error {
	states, err := LoadState(workspaceRoot)
	if err != nil {
		return err
	}
	if _, ok := states[profile]; !ok {
		return nil
	}
	delete(states, profile)
	data, err := json.MarshalIndent(states, "", "  ")
	if err != nil {
		return err
	}
	return writeStateAtomic(StatePath(workspaceRoot), data)
}

// writeStateAtomic writes through a temp file + rename so a crash never
// truncates the run-state record (config.toml gets the same treatment in
// Config.Save).
func writeStateAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// containerFingerprintFields lists exactly the resolved-profile fields that
// are baked into a container at creation time. Shell and Terminal are
// deliberately absent: they are applied per exec and take effect without a
// recreate, so changing them must not flag the container as drifted.
type containerFingerprintFields struct {
	OS                  string            `json:"os"`
	Arch                string            `json:"arch"`
	GuiMode             string            `json:"gui_mode"`
	HomeMode            string            `json:"home_mode"`
	HomeVolume          string            `json:"home_volume"`
	NetworkMode         string            `json:"network_mode"`
	ShareRuntime        string            `json:"share_runtime"`
	NestedContainerMode string            `json:"nested_container_mode"`
	ShmSize             string            `json:"shm_size"`
	PidsLimit           int               `json:"pids_limit"`
	Entrypoint          string            `json:"entrypoint"`
	QemuMode            string            `json:"qemu_mode"`
	RuntimeDialect      string            `json:"runtime_dialect"`
	GPU                 bool              `json:"gpu"`
	Audio               bool              `json:"audio"`
	KVM                 bool              `json:"kvm"`
	Mounts              []MountSpec       `json:"mounts"`
	Envs                map[string]string `json:"envs"`
	Sandbox             string            `json:"sandbox,omitempty"`
	Exposure            string            `json:"exposure,omitempty"`
	ImageTag            string            `json:"image_tag"`
	Recipe              string            `json:"recipe"`
}

// ContainerFingerprint hashes the creation-baked configuration so a stored
// fingerprint can be compared on later runs. The runtime dialect names the
// engine family (spod, podman, ...), not the binary path: a rebuilt wrapper
// must not invalidate the container. The recipe hash folds in the image
// inputs, because a rebuilt image is a different container even when the
// tag stays the same.
func ContainerFingerprint(p *ResolvedProfile, runtimeDialect, imageTag, recipeHash string) string {
	fields := containerFingerprintFields{
		OS:                  p.OS,
		Arch:                p.Arch,
		GuiMode:             p.GuiMode,
		HomeMode:            p.HomeMode,
		HomeVolume:          p.HomeVolume,
		NetworkMode:         p.NetworkMode,
		ShareRuntime:        p.ShareRuntime,
		NestedContainerMode: p.NestedContainerMode,
		ShmSize:             p.ShmSize,
		PidsLimit:           p.PidsLimit,
		Entrypoint:          p.Entrypoint,
		QemuMode:            p.QemuMode,
		RuntimeDialect:      runtimeDialect,
		GPU:                 p.Hardware.GPU,
		Audio:               p.Hardware.Audio,
		KVM:                 p.Hardware.KVM,
		Mounts:              p.Mounts,
		Envs:                p.Envs,
		Sandbox:             p.Sandbox,
		Exposure:            p.Exposure,
		ImageTag:            imageTag,
		Recipe:              recipeHash,
	}
	// json.Marshal emits struct fields in declaration order and map keys
	// sorted, so the encoding is canonical for identical inputs.
	data, err := json.Marshal(fields)
	if err != nil {
		// The struct only holds JSON-encodable types; a failure here is a
		// programming error. Hash whatever we got so runs never block.
		data = []byte(err.Error())
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// RecipeHash hashes the Containerfile and package list an image is built
// from. Empty Containerfile bytes yield "" so runs without a recipe never
// look drifted.
func RecipeHash(containerfile, packages []byte) string {
	if len(containerfile) == 0 {
		return ""
	}
	h := sha256.New()
	h.Write(containerfile)
	h.Write([]byte{'\n'})
	if len(packages) > 0 {
		h.Write(packages)
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}
