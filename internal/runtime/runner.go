package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	goRuntime "runtime"

	"ws/internal/runtimemod"
)

// isSelfBinary checks if the binary path points to the running ws process.
func isSelfBinary(bin string) bool {
	self, err := os.Executable()
	if err == nil && self != "" && (bin == self || filepath.Clean(bin) == filepath.Clean(self)) {
		return true
	}
	if err == nil {
		selfInfo, selfErr := os.Stat(self)
		binInfo, binErr := os.Stat(bin)
		if selfErr == nil && binErr == nil {
			return os.SameFile(selfInfo, binInfo)
		}
	}
	return bin == "ws" || bin == "./ws" || bin == "ws.exe"
}

// RuntimeCmd prepares an *exec.Cmd for an external or embedded container engine.
func RuntimeCmd(runtimeBin, runtimeName string, args ...string) *exec.Cmd {
	if strings.HasSuffix(runtimeBin, ".test") {
		return exec.Command("false")
	}
	if runtimeName == "spod" && isSelfBinary(runtimeBin) {
		fullArgs := append([]string{"spod"}, args...)
		return exec.Command(runtimeBin, fullArgs...)
	}
	return exec.Command(runtimeBin, args...)
}

// RunCommand executes a command attaching stdin/stdout/stderr directly.
func RunCommand(bin string, args ...string) error {
	cmd := exec.Command(bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// While child command runs interactively, ignore SIGINT/SIGQUIT in parent
	// so child process (e.g. interactive shell) can handle Ctrl+C normally.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, forwardableSignals()...)
	defer signal.Stop(sigCh)

	return cmd.Run()
}

// ContainerStatus represents the runtime state of a container.
type ContainerStatus struct {
	Exists        bool
	Running       bool
	Status        string
	Image         string
	NeedsRecreate bool
}

// InspectContainer checks whether a container exists, whether it is running, and whether it needs recreation.
func InspectContainer(runtimeBin, runtimeName, containerName string) (ContainerStatus, error) {
	if strings.HasSuffix(runtimeBin, ".test") {
		return ContainerStatus{Exists: false, Running: false, Status: "not_found"}, nil
	}
	args := inspectContainerArgv(runtimeName, containerName)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if runtimeName == "spod" && isSelfBinary(runtimeBin) {
		cmd = exec.CommandContext(ctx, runtimeBin, append([]string{"spod"}, args...)...)
	} else {
		cmd = exec.CommandContext(ctx, runtimeBin, args...)
	}
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ContainerStatus{}, fmt.Errorf("inspecting container %q timed out after 2s: %w", containerName, ctx.Err())
		}
		if exitErr, ok := err.(*exec.ExitError); ok {
			stderr := strings.ToLower(string(exitErr.Stderr))
			if strings.Contains(stderr, "no such") || strings.Contains(stderr, "not found") || strings.Contains(stderr, "does not exist") || strings.Contains(stderr, "no container") {
				return ContainerStatus{Exists: false, Running: false, Status: "not_found"}, nil
			}
			return ContainerStatus{}, fmt.Errorf("inspecting container %q failed: %w: %s", containerName, err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return ContainerStatus{}, fmt.Errorf("inspecting container %q: %w", containerName, err)
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return ContainerStatus{}, fmt.Errorf("inspecting container %q returned empty output", containerName)
	}
	parts := strings.Split(trimmed, "|")
	if len(parts) == 0 || parts[0] == "" {
		return ContainerStatus{}, fmt.Errorf("inspecting container %q returned malformed output: %q", containerName, trimmed)
	}
	status := parts[0]
	cmdStr := ""
	imageStr := ""
	if len(parts) > 1 {
		cmdStr = parts[1]
	}
	if len(parts) > 2 {
		imageStr = parts[2]
	}

	// Persistent containers must have sleep infinity or shell trap as their PID 1 keeper process.
	// If an existing container was created with an old entrypoint, or is in an unrecoverable dead/error state, mark for recreate.
	needsRecreate := false
	if !strings.Contains(cmdStr, "sleep") {
		needsRecreate = true
	}
	if status == "dead" || status == "error" {
		needsRecreate = true
	}

	return ContainerStatus{
		Exists:        true,
		Running:       status == "running",
		Status:        status,
		Image:         imageStr,
		NeedsRecreate: needsRecreate,
	}, nil
}

// StartContainer starts the named container in the background without attaching stdin.
func StartContainer(runtimeBin, runtimeName, containerName string) error {
	cmd := RuntimeCmd(runtimeBin, runtimeName, "start", containerName)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	// Wait up to 5 seconds for container to report running
	for i := 0; i < 25; i++ {
		st, _ := InspectContainer(runtimeBin, runtimeName, containerName)
		if st.Running {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	st, _ := InspectContainer(runtimeBin, runtimeName, containerName)
	if !st.Running {
		return fmt.Errorf("container %s failed to reach running state (status: %s)", containerName, st.Status)
	}
	return nil
}

// StopContainer stops the named container and terminates all background processes inside it.
func StopContainer(runtimeBin, runtimeName, containerName string) error {
	if !strings.HasSuffix(runtimeBin, ".test") {
		killCmd := RuntimeCmd(runtimeBin, runtimeName, "exec", containerName, "sh", "-c",
			"kill -TERM -1 2>/dev/null || sudo kill -TERM -1 2>/dev/null || true; sleep 0.15; kill -KILL -1 2>/dev/null || sudo kill -KILL -1 2>/dev/null || true")
		_ = killCmd.Run()
	}
	cmd := RuntimeCmd(runtimeBin, runtimeName, "stop", containerName)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	CleanCgroup(containerName)
	return err
}

// CleanCgroup terminates lingering processes in the container's cgroup or process tree on the host.
func CleanCgroup(containerName string) {
	if containerName == "" {
		return
	}
	if u, err := user.Current(); err == nil {
		direct := fmt.Sprintf("/sys/fs/cgroup/user.slice/user-%s.slice/user@%s.service/app.slice/%s/cgroup.kill", u.Uid, u.Uid, containerName)
		if fileExists(direct) {
			_ = os.WriteFile(direct, []byte("1\n"), 0644)
		}
	}
	killHostContainerTree(containerName)
}

func killHostContainerTree(containerName string) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	selfPID := os.Getpid()
	ppidMap := make(map[int][]int)
	var roots []int

	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 1 || pid == selfPID {
			continue
		}
		if statBytes, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat")); err == nil {
			s := string(statBytes)
			if rpar := strings.LastIndexByte(s, ')'); rpar != -1 && rpar+2 < len(s) {
				fields := strings.Fields(s[rpar+2:])
				if len(fields) >= 2 {
					if ppid, err := strconv.Atoi(fields[1]); err == nil {
						ppidMap[ppid] = append(ppidMap[ppid], pid)
					}
				}
			}
		}
		// Only target verified spod monitor processes for this exact container name.
		// Never scan host process environ for generic HOSTNAME or WS_CONTAINER_NAME!
		if cmdBytes, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline")); err == nil {
			parts := strings.Split(strings.TrimRight(string(cmdBytes), "\x00"), "\x00")
			for i := 0; i+2 < len(parts); i++ {
				if parts[i] == "__monitor" && (parts[i+1] == "run" || parts[i+1] == "start") && parts[i+2] == containerName {
					roots = append(roots, pid)
					break
				}
			}
		}
	}

	visited := make(map[int]bool)
	var killTree func(p int)
	killTree = func(p int) {
		if visited[p] || p <= 1 || p == selfPID {
			return
		}
		visited[p] = true
		for _, child := range ppidMap[p] {
			killTree(child)
		}
		_ = killPid(p)
	}
	for _, r := range roots {
		killTree(r)
	}
}

// RemoveContainer removes the named container. If force is true, it stops the container first.
// Without force, it does not stop, kill, or signal processes.
func RemoveContainer(runtimeBin, runtimeName, containerName string, force bool) error {
	if force {
		if !strings.HasSuffix(runtimeBin, ".test") {
			killCmd := RuntimeCmd(runtimeBin, runtimeName, "exec", containerName, "sh", "-c",
				"kill -TERM -1 2>/dev/null || sudo kill -TERM -1 2>/dev/null || true; sleep 0.15; kill -KILL -1 2>/dev/null || sudo kill -KILL -1 2>/dev/null || true")
			_ = killCmd.Run()
		}
		CleanCgroup(containerName)
	}
	args := []string{"rm"}
	if force {
		args = append(args, "-f")
	}
	args = append(args, containerName)
	cmd := RuntimeCmd(runtimeBin, runtimeName, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if force {
		CleanCgroup(containerName)
	}
	return err
}

// RenameContainer renames a container via the runtime's rename command. The
// container must be stopped; named volumes and logs follow it.
func RenameContainer(runtimeBin, runtimeName, oldName, newName string) error {
	cmd := RuntimeCmd(runtimeBin, runtimeName, "rename", oldName, newName)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// ContainerLogs streams or dumps logs from the container.
func ContainerLogs(runtimeBin, runtimeName, containerName string, tail int, follow bool) error {
	args := []string{"logs"}
	if tail > 0 {
		args = append(args, "--tail", fmt.Sprintf("%d", tail))
	}
	if follow {
		args = append(args, "-f")
	}
	args = append(args, containerName)
	cmd := RuntimeCmd(runtimeBin, runtimeName, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// RemoveImage removes the named image tag from the local container store.
func RemoveImage(runtimeBin, runtimeName, imageTag string, force bool) error {
	args := []string{"rmi"}
	if force {
		args = append(args, "-f")
	}
	args = append(args, imageTag)
	cmd := RuntimeCmd(runtimeBin, runtimeName, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// ImageExists checks whether an image tag exists in the local store.
func ImageExists(runtimeBin, runtimeName, imageTag string) bool {
	cmd := RuntimeCmd(runtimeBin, runtimeName, imageExistsArgs(runtimeName, imageTag)...)
	return cmd.Run() == nil
}

// BuildOrPullImage builds imageTag from containerfilePath; under spod
// without a Containerfile, the base image is pulled instead.
func BuildOrPullImage(runtimeBin, runtimeName, containerfilePath, buildContext, imageTag, baseImage string, extraArgs ...string) error {
	if runtimeName == "spod" && containerfilePath == "" {
		target := baseImage
		if target == "" {
			target = imageTag
		}
		if ImportExternalImage(runtimeBin, target) {
			return nil
		}
		fmt.Printf("[ws] Pulling base image %s...\n", target)
		cmd := RuntimeCmd(runtimeBin, runtimeName, "pull", target)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	if !isNativeRuntime(runtimeName) {
		if def := defFor(runtimeName); def != nil && !def.Capabilities.Effective(goRuntime.GOOS).Bool("build") {
			return fmt.Errorf("runtime module %q cannot build images (no build capability); pull %s with a build-capable runtime and import it instead", runtimeName, imageTag)
		}
	}
	args := BuildImageArgs(containerfilePath, buildContext, imageTag, extraArgs)
	fmt.Printf("[ws] Building image %s from %s (context: %s)...\n", imageTag, containerfilePath, buildContext)
	cmd := RuntimeCmd(runtimeBin, runtimeName, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// ImportExternalImage looks for target in the user's existing external
// engine storage and imports it into the spod store via spod import-oci.
// Candidate sources are the discovered runtime modules that declare both
// image_exists (presence check) and image_save_oci (OCI-archive export);
// modules without a save op are named as unbridgeable rather than silently
// skipped. It reports whether the image was imported and prints everything
// it does.
func ImportExternalImage(runtimeBin, target string) bool {
	defs, err := runtimemod.Discover("")
	if err != nil {
		return false
	}
	for _, def := range runtimemod.SortedByPriority(defs) {
		checkArgv, hasCheck := def.Ops["image_exists"]
		if !hasCheck {
			continue
		}
		bin, ok := runtimemod.ResolveBinaryPath(def)
		if !ok {
			continue
		}
		check := exec.Command(bin, runtimemod.ExpandArgs(checkArgv, map[string]string{"ref": target})...)
		if check.Run() != nil {
			continue
		}
		saveArgv, hasSave := def.Ops["image_save_oci"]
		if !hasSave {
			fmt.Printf("[ws] %s found in %s storage; importing from %s is not supported yet — pulling instead (see the ws backlog: image bridge formats)\n",
				target, def.ID, def.ID)
			continue
		}
		archive, err := os.CreateTemp("", "ws-import-*.tar")
		if err != nil {
			continue
		}
		archive.Close()
		defer os.Remove(archive.Name())
		fmt.Printf("[ws] spod store lacks %s — found in %s storage; importing (no download)\n", target, def.ID)
		saveArgvExpanded := runtimemod.ExpandArgs(saveArgv, map[string]string{"ref": target})
		save := exec.Command(bin, saveArgvExpanded...)
		saveErrFile, _ := os.CreateTemp("", "ws-import-*.err")
		save.Stderr = saveErrFile
		if err := func() error {
			out, err := os.OpenFile(archive.Name(), os.O_WRONLY|os.O_TRUNC, 0600)
			if err != nil {
				return err
			}
			defer out.Close()
			save.Stdout = out
			return save.Run()
		}(); err != nil {
			saveErrFile.Seek(0, 0)
			diag, _ := io.ReadAll(saveErrFile)
			saveErrFile.Close()
			fmt.Printf("[ws] reading %s from %s failed: %v%s\n", target, def.ID, err, strings.TrimSpace(string(diag)))
			return false
		}
		saveErrFile.Close()
		importCmd := RuntimeCmd(runtimeBin, "spod", "import-oci", target, archive.Name())
		output, err := importCmd.CombinedOutput()
		os.Stdout.Write(output)
		// A ws binary whose embedded engine predates import-oci prints the
		// command help and EXITS ZERO (cobra runs the help of a parent
		// without a Run), which would otherwise read as a successful
		// import that never happened.
		if strings.Contains(string(output), "Usage:") {
			fmt.Printf("[ws] this ws binary's embedded engine predates import-oci — rebuild ws and retry\n")
			return false
		}
		if err != nil {
			fmt.Printf("[ws] importing %s into the spod store failed: %v — pulling instead\n", target, err)
			return false
		}
		return true
	}
	return false
}
