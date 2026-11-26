package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/runtime"
	"ws/internal/services"
)

// ResolvedService holds a unified service definition from config.toml or ws.lua.
type ResolvedService = services.ResolvedService

var containerUpdateRan = map[string]bool{}

// ensureSelfBinaryInContainer makes a Linux `ws` executable available at
// /usr/local/bin/ws inside the container. On Linux the host binary is bind
// mounted by the runtime; on other hosts (macOS) a Linux build is copied in
// so in-container services such as `ws proxy` and `ws web` work. It returns
// true when the container can execute `ws`.
func ensureSelfBinaryInContainer(host *runtime.HostInfo, containerName string) bool {
	if host == nil || containerName == "" {
		return false
	}

	if goruntime.GOOS == "linux" {
		selfBin, err := os.Executable()
		if err != nil || selfBin == "" || strings.HasSuffix(selfBin, ".test") {
			return false
		}
		fi, err := os.Stat(selfBin)
		if err != nil {
			return false
		}
		if containerSelfBinaryMatches(host, containerName, fi.Size()) {
			return true
		}
		data, err := os.ReadFile(selfBin)
		if err != nil {
			return false
		}
		return installSelfBinary(host, containerName, data)
	}

	bin, err := linuxSelfBinary(host, containerName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[ws] note: in-container `ws` unavailable: %v\n", err)
		return false
	}
	fi, err := os.Stat(bin)
	if err != nil {
		return false
	}
	if containerSelfBinaryMatches(host, containerName, fi.Size()) {
		return true
	}
	data, err := os.ReadFile(bin)
	if err != nil {
		return false
	}
	return installSelfBinary(host, containerName, data)
}

// containerSelfBinaryMatches reports whether the container already carries a
// ws binary of the given size. Size is enough to notice a rebuilt host binary
// without hashing 20 MB over the engine API on every service start.
func containerSelfBinaryMatches(host *runtime.HostInfo, containerName string, size int64) bool {
	script := fmt.Sprintf("[ -x /usr/local/bin/ws ] && [ \"$(wc -c < /usr/local/bin/ws 2>/dev/null)\" = \"%d\" ]", size)
	cmd := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, "exec", containerName, "sh", "-c", script)
	return cmd.Run() == nil
}

// installSelfBinary streams a Linux ws executable into the container.
func installSelfBinary(host *runtime.HostInfo, containerName string, data []byte) bool {
	cmd := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, "exec", "-i", containerName, "sh", "-c",
		"sudo tee /usr/local/bin/ws.new >/dev/null && sudo chmod 755 /usr/local/bin/ws.new && sudo mv -f /usr/local/bin/ws.new /usr/local/bin/ws")
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Run() == nil
}

// linuxSelfBinary locates (or builds and caches) a Linux ws binary for the
// container architecture. A user can drop a release binary in
// ~/.local/share/ws/bin/ws-linux-<arch>, next to the host ws executable, or
// point WS_LINUX_BINARY at one; otherwise a source checkout is built with the
// local Go toolchain.
func linuxSelfBinary(host *runtime.HostInfo, containerName string) (string, error) {
	arch := containerGOARCH(host, containerName)
	cacheDir := linuxBinaryCacheDir()
	cachePath := filepath.Join(cacheDir, "ws-linux-"+arch)

	var candidates []string
	if p := os.Getenv("WS_LINUX_BINARY"); p != "" {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, cachePath)
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "ws-linux-"+arch))
	}
	for _, p := range candidates {
		if isLinuxELF(p) {
			return p, nil
		}
	}

	srcRoot := findWSSourceRoot()
	if srcRoot == "" {
		return "", fmt.Errorf("no ws-linux-%s binary found; set WS_LINUX_BINARY, place one in %s, or run ws from a source checkout so it can be built", arch, cacheDir)
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "[ws] Building in-container ws (%s) from %s...\n", arch, srcRoot)
	cmd := exec.Command("go", "build", "-trimpath", "-tags", "netgo osusergo", "-o", cachePath, ".")
	cmd.Dir = srcRoot
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch, "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("building Linux ws: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if !isLinuxELF(cachePath) {
		return "", fmt.Errorf("build did not produce a Linux binary at %s", cachePath)
	}
	return cachePath, nil
}

// containerGOARCH maps the container's uname to a Go architecture name.
func containerGOARCH(host *runtime.HostInfo, containerName string) string {
	cmd := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, "exec", containerName, "uname", "-m")
	out, err := cmd.Output()
	if err != nil {
		return goruntime.GOARCH
	}
	switch strings.TrimSpace(string(out)) {
	case "aarch64", "arm64":
		return "arm64"
	case "x86_64", "amd64":
		return "amd64"
	case "armv7l", "armv6l", "arm":
		return "arm"
	case "riscv64":
		return "riscv64"
	case "i386", "i686", "386":
		return "386"
	}
	return goruntime.GOARCH
}

func linuxBinaryCacheDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "share", "ws", "bin")
	}
	return filepath.Join(os.TempDir(), "ws-bin")
}

func isLinuxELF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [4]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return false
	}
	return hdr[0] == 0x7f && hdr[1] == 'E' && hdr[2] == 'L' && hdr[3] == 'F'
}

// findWSSourceRoot walks up from the running executable and the current
// directory looking for this repository (go.mod module ws plus templates).
func findWSSourceRoot() string {
	if root := os.Getenv("WS_SOURCE_DIR"); root != "" {
		return root
	}
	var starts []string
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	if cwd, err := os.Getwd(); err == nil {
		starts = append(starts, cwd)
	}
	for _, start := range starts {
		for i := 0; i < 8 && start != ""; i++ {
			if isWSSourceRoot(start) {
				return start
			}
			parent := filepath.Dir(start)
			if parent == start {
				break
			}
			start = parent
		}
	}
	return ""
}

func isWSSourceRoot(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || !strings.Contains(string(data), "module ws") {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, "templates", "modules"))
	return err == nil && info.IsDir()
}

func loadStateMap(wsRoot string) map[string]any {
	return services.LoadStateMap(wsRoot)
}

func resolveWorkspaceServices(wsRoot string, profileName ...string) ([]ResolvedService, error) {
	p := flagProfile
	if len(profileName) > 0 && profileName[0] != "" {
		p = profileName[0]
	}
	return services.ResolveWorkspaceServices(wsRoot, p, flagConfigPath)
}

func isServiceRunning(host *runtime.HostInfo, containerName string, svc ResolvedService) bool {
	return services.IsServiceRunning(host, containerName, svc)
}

func isHostPortBound(port string) bool {
	return services.IsHostPortBound(port)
}

func stopSingleService(host *runtime.HostInfo, containerName string, svc ResolvedService) error {
	return services.StopSingleService(host, containerName, svc)
}

// startSingleService launches a background service inside the container and records its PID.
// containerPublishesPort reports whether the engine already publishes this
// port for the container. That port-forward binds the host port for as long
// as the container runs — it is the container's own listener, not a foreign
// holder to evict or warn about.
func containerPublishesPort(host *runtime.HostInfo, containerName, port string) bool {
	if host == nil || containerName == "" {
		return false
	}
	p := strings.TrimPrefix(port, ":")
	return runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, "port", containerName, p).Run() == nil
}

func startSingleService(wsRoot, profileName string, svc ResolvedService) error {
	if len(svc.Command) == 0 {
		return nil
	}

	var profArgs []string
	if profileName != "" {
		profArgs = []string{profileName}
	}
	haveSelfBinary := false
	prof, host, rErr := resolveContext(wsRoot, profArgs)
	if rErr == nil && host != nil && prof != nil {
		if isServiceRunning(host, prof.ContainerName, svc) {
			return nil
		}
		// Remove stale PID file before starting
		_ = stopSingleService(host, prof.ContainerName, svc)
		haveSelfBinary = ensureSelfBinaryInContainer(host, prof.ContainerName)
		if svc.Port != "" && isHostPortBound(svc.Port) && !containerPublishesPort(host, prof.ContainerName, svc.Port) {
			if services.EvictStalePortHolder(svc.Port, svc.Name) {
				fmt.Printf("[ws] Freed stale port :%s from previous container instance before starting module %s.\n", strings.TrimPrefix(svc.Port, ":"), svc.Name)
			} else if isHostPortBound(svc.Port) {
				fmt.Printf("[ws] Warning: port :%s for module %s appears to be in use on the host; startup may fail.\n", strings.TrimPrefix(svc.Port, ":"), svc.Name)
			}
		}
	}

	pidFile := fmt.Sprintf("/tmp/ws-svc-%s.pid", svc.Name)
	logFile := fmt.Sprintf("/tmp/ws-svc-%s.log", svc.Name)
	execCmd := svc.Command
	env := make(map[string]string, len(svc.Env)+1)
	for k, v := range svc.Env {
		env[k] = v
	}
	isHTTPModule := (svc.Protocol == "" || svc.Protocol == "http") && svc.Port != "" && svc.Name != "web"
	if isHTTPModule && len(svc.TemplateCommand) > 0 {
		if !haveSelfBinary {
			fmt.Fprintf(os.Stderr, "[ws] Warning: in-container ws is unavailable; starting %s without the auth proxy.\n", svc.Name)
		} else {
			bindAddr := env["WS_BIND_ADDR"]
			if bindAddr == "" {
				bindAddr = "127.0.0.1"
			}
			exp := svc.Exposure
			if exp == "" {
				exp = "localhost"
			}
			execCmd = append([]string{
				"ws", "proxy",
				"--name", svc.Name,
				"--port", strings.TrimPrefix(svc.Port, ":"),
				"--exposure", exp,
				"--bind", bindAddr,
				"--",
			}, svc.TemplateCommand...)
			for k, v := range svc.TemplateEnv {
				env[k] = v
			}
		}
	}
	quoted := make([]string, len(execCmd))
	for i, arg := range execCmd {
		if strings.ContainsAny(arg, " \t\"'$\\&;|<>()") {
			quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
		} else {
			quoted[i] = arg
		}
	}
	binName := svc.Command[0]
	checkBin := ""
	if binName != "sh" && binName != "bash" && binName != "sudo" && !strings.Contains(binName, "/") {
		checkBin = fmt.Sprintf("if ! command -v %q >/dev/null 2>&1; then echo \"executable '%s' not found in container PATH\" >&2; exit 127; fi; ", binName, binName)
	}
	bgCmd := fmt.Sprintf("export WS_SERVICE_NAME=%q; %srm -f %s; nohup %s >%s 2>&1 & pid=$!; echo $pid > %s; sleep 0.25; if ! kill -0 $pid 2>/dev/null; then echo \"Module %s exited immediately after startup:\" >&2; tail -n 10 %s >&2; exit 1; fi",
		svc.Name, checkBin, pidFile, strings.Join(quoted, " "), logFile, pidFile, svc.Name, logFile)
	env["WS_SERVICE_NAME"] = svc.Name
	_, _, errStr, err := execInWorkspaceContainer(wsRoot, profileName, []string{"sh", "-c", bgCmd}, env, svc.WorkDir, true)
	if err != nil && strings.Contains(errStr, "not found in container PATH") && prof != nil && host != nil && len(prof.UpdateCommand) > 0 && !containerUpdateRan[prof.ContainerName] {
		containerUpdateRan[prof.ContainerName] = true
		fmt.Printf("[ws] Module %s failed to start; running configured update_command in %s...\n", svc.Name, prof.ContainerName)
		uCmd := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, append([]string{"exec", prof.ContainerName}, prof.UpdateCommand...)...)
		uCmd.Stdout = os.Stdout
		uCmd.Stderr = os.Stderr
		if uCmd.Run() == nil {
			_, _, errStr, err = execInWorkspaceContainer(wsRoot, profileName, []string{"sh", "-c", bgCmd}, env, svc.WorkDir, true)
		}
	}
	if err != nil && errStr != "" {
		fmt.Printf("[ws] Warning: failed to start module %s: %s\n", svc.Name, strings.TrimSpace(errStr))
	}
	if err == nil && svc.Port != "" {
		for i := 0; i < 20; i++ {
			if isHostPortBound(svc.Port) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return err
}

// ensureAndPrintServices auto-starts enabled services in the running container and displays a status table.
func ensureAndPrintServices(wsRoot string, prof *config.ResolvedProfile, host *runtime.HostInfo) {
	services, err := resolveWorkspaceServices(wsRoot, prof.Name)
	if err != nil || len(services) == 0 {
		return
	}

	// Start enabled services that are not yet running
	for _, svc := range services {
		if !svc.Enabled {
			continue
		}
		if !isServiceRunning(host, prof.ContainerName, svc) {
			_ = startSingleService(wsRoot, prof.Name, svc)
		}
	}

	printServiceStatusTable(services, host, prof.ContainerName, true)
}

func printServiceStatusTable(services []ResolvedService, host *runtime.HostInfo, containerName string, containerRunning bool) {
	if len(services) == 0 {
		return
	}
	headerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
	goodStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#04B575"))
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))

	fmt.Println()
	fmt.Println(headerStyle.Render(fmt.Sprintf("Container Modules (%s):", containerName)))
	fmt.Printf("  %-12s  %-16s  %-28s  %s\n", "STATUS", "MODULE", "ACCESS URL", "DESCRIPTION")
	for _, svc := range services {
		running := false
		if containerRunning && host != nil && containerName != "" {
			running = isServiceRunning(host, containerName, svc)
		}
		statusLabel := dimStyle.Render("○ stopped")
		if running {
			statusLabel = goodStyle.Render("● running")
		} else if !svc.Enabled {
			statusLabel = dimStyle.Render("◌ disabled")
		}
		accessURL := svc.AccessURL
		if accessURL == "" {
			accessURL = svc.CalcAccessURL()
		}
		if accessURL == "" {
			accessURL = "-"
		}
		pad := 14 - lipgloss.Width(statusLabel)
		if pad < 2 {
			pad = 2
		}
		desc := svc.CleanDesc()
		fmt.Printf("  %s%s%-16s  %-28s  %s\n", statusLabel, strings.Repeat(" ", pad), svc.Name, accessURL, desc)
	}
	wsToken := ""
	for _, svc := range services {
		if svc.Env != nil && svc.Env["WS_AUTH_TOKEN"] != "" {
			wsToken = svc.Env["WS_AUTH_TOKEN"]
			break
		}
	}
	if wsToken != "" {
		fmt.Printf("\n  %s %s %s\n",
			headerStyle.Render("Access Token:"),
			wsToken,
			dimStyle.Render("(shared across HTTP modules via ?token=<tok> or browser login; 'ws token --rotate')"))
	}
	fmt.Println()
}

// newServiceCommand builds `ws service list|status|start|stop [name]`.
func newServiceCommand(wsRoot string) *cobra.Command {
	serviceCmd := &cobra.Command{
		Use:     "service",
		Aliases: []string{"services", "svc"},
		Short:   "Manage background container services defined in .ws/config.toml or .ws/ws.lua",
	}

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls", "status"},
		Short:   "List workspace services and their live status",
		RunE: func(cmd *cobra.Command, args []string) error {
			services, err := resolveWorkspaceServices(wsRoot)
			if err != nil {
				return err
			}
			if len(services) == 0 {
				fmt.Println("[ws] No services configured (define [services.<name>] in .ws/config.toml or ws.service in .ws/ws.lua).")
				return nil
			}
			prof, host, err := resolveContext(wsRoot, nil)
			running := false
			cName := ""
			if err == nil && host != nil && prof != nil {
				cName = prof.ContainerName
				if st, sErr := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, cName); sErr == nil {
					running = st.Running
				}
			}
			printServiceStatusTable(services, host, cName, running)
			return nil
		},
	}

	startCmd := &cobra.Command{
		Use:   "start [service-name...]",
		Short: "Start registered service(s) inside the workspace container",
		RunE: func(cmd *cobra.Command, args []string) error {
			services, err := resolveWorkspaceServices(wsRoot)
			if err != nil {
				return err
			}
			byName := make(map[string]ResolvedService, len(services))
			for _, s := range services {
				byName[s.Name] = s
			}
			targets := args
			if len(targets) == 0 {
				for _, s := range services {
					if s.Enabled {
						targets = append(targets, s.Name)
					}
				}
			}
			for _, name := range targets {
				svc, ok := byName[name]
				if !ok {
					return fmt.Errorf("service %q is not configured in .ws/config.toml or .ws/ws.lua", name)
				}
				fmt.Printf("[ws] Starting service %s (%s)...\n", name, strings.Join(svc.Command, " "))
				if err := startSingleService(wsRoot, flagProfile, svc); err != nil {
					return fmt.Errorf("starting service %s: %w", name, err)
				}
			}
			prof, host, err := resolveContext(wsRoot, nil)
			if err == nil {
				printServiceStatusTable(services, host, prof.ContainerName, true)
			}
			return nil
		},
	}

	stopCmd := &cobra.Command{
		Use:   "stop [service-name...]",
		Short: "Stop running service(s) inside the workspace container",
		RunE: func(cmd *cobra.Command, args []string) error {
			services, err := resolveWorkspaceServices(wsRoot)
			if err != nil {
				return err
			}
			prof, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			byName := make(map[string]ResolvedService, len(services))
			for _, s := range services {
				byName[s.Name] = s
			}
			targets := args
			if len(targets) == 0 {
				for _, s := range services {
					targets = append(targets, s.Name)
				}
			}
			for _, name := range targets {
				svc, ok := byName[name]
				if !ok {
					return fmt.Errorf("service %q is not configured", name)
				}
				fmt.Printf("[ws] Stopping service %s...\n", name)
				_ = stopSingleService(host, prof.ContainerName, svc)
			}
			printServiceStatusTable(services, host, prof.ContainerName, true)
			return nil
		},
	}

	var svcLogsTail int
	var svcLogsFollow bool
	logsCmd := &cobra.Command{
		Use:   "logs <service-name>",
		Short: "View or follow logs for a container background service",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return streamServiceLog(wsRoot, flagProfile, args[0], svcLogsTail, svcLogsFollow)
		},
	}
	logsCmd.Flags().IntVar(&svcLogsTail, "tail", 100, "Number of lines to show from the end")
	logsCmd.Flags().BoolVarP(&svcLogsFollow, "follow", "f", false, "Follow log output in real time")

	var infoJSON bool
	infoCmd := &cobra.Command{
		Use:   "info <service-name>",
		Short: "Display detailed diagnostic and connection information for a service",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			serviceName := args[0]
			services, err := resolveWorkspaceServices(wsRoot)
			if err != nil {
				return err
			}
			var found *ResolvedService
			for i := range services {
				if services[i].Name == serviceName {
					found = &services[i]
					break
				}
			}
			if found == nil {
				return fmt.Errorf("service %q not found in workspace", serviceName)
			}

			prof, host, err := resolveContext(wsRoot, nil)
			running := false
			cName := ""
			if err == nil && host != nil && prof != nil {
				cName = prof.ContainerName
				if st, sErr := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, cName); sErr == nil && st.Running {
					running = isServiceRunning(host, cName, *found)
				}
			}
			found.Running = running

			if infoJSON {
				type serviceInfoJSON struct {
					Name        string            `json:"name"`
					Status      string            `json:"status"`
					Running     bool              `json:"running"`
					Container   string            `json:"container"`
					Description string            `json:"description,omitempty"`
					Port        string            `json:"port,omitempty"`
					Exposure    string            `json:"exposure,omitempty"`
					AccessURL   string            `json:"access_url,omitempty"`
					HealthURL   string            `json:"health_url,omitempty"`
					DataPaths   []string          `json:"data_paths,omitempty"`
					Command     []string          `json:"command"`
					Env         map[string]string `json:"env,omitempty"`
					Enabled     bool              `json:"enabled"`
				}
				statusStr := "stopped"
				if running {
					statusStr = "running"
				} else if !found.Enabled {
					statusStr = "disabled"
				}
				info := serviceInfoJSON{
					Name:        found.Name,
					Status:      statusStr,
					Running:     running,
					Container:   cName,
					Description: found.CleanDesc(),
					Port:        found.Port,
					Exposure:    found.Exposure,
					AccessURL:   found.CalcAccessURL(),
					HealthURL:   found.HealthURL,
					DataPaths:   found.DataPaths,
					Command:     found.Command,
					Env:         found.Env,
					Enabled:     found.Enabled,
				}
				data, mErr := json.MarshalIndent(info, "", "  ")
				if mErr != nil {
					return mErr
				}
				fmt.Println(string(data))
				return nil
			}

			headerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
			goodStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#04B575"))
			dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
			keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#888888"))

			statusLabel := dimStyle.Render("○ stopped")
			if running {
				statusLabel = goodStyle.Render("● running")
			} else if !found.Enabled {
				statusLabel = dimStyle.Render("◌ disabled")
			}

			accessURL := found.CalcAccessURL()
			if accessURL == "" {
				accessURL = "-"
			}

			port := found.Port
			if port == "" {
				port = "-"
			} else if !strings.HasPrefix(port, ":") {
				port = ":" + port
			}

			fmt.Println()
			fmt.Println(headerStyle.Render(fmt.Sprintf("Module: %s", found.Name)))
			fmt.Printf("  %-16s %s\n", keyStyle.Render("Status:"), statusLabel)
			if cName != "" {
				fmt.Printf("  %-16s %s\n", keyStyle.Render("Container:"), cName)
			}
			if found.Description != "" {
				fmt.Printf("  %-16s %s\n", keyStyle.Render("Description:"), found.CleanDesc())
			}
			fmt.Printf("  %-16s %s\n", keyStyle.Render("Port:"), port)
			fmt.Printf("  %-16s %s\n", keyStyle.Render("Exposure:"), found.Exposure)
			fmt.Printf("  %-16s %s\n", keyStyle.Render("Access URL:"), accessURL)
			if found.HealthURL != "" {
				fmt.Printf("  %-16s %s\n", keyStyle.Render("Health URL:"), found.HealthURL)
			}
			if len(found.DataPaths) > 0 {
				fmt.Printf("  %-16s %s\n", keyStyle.Render("Data Paths:"), strings.Join(found.DataPaths, ", "))
			}
			if len(found.Command) > 0 {
				fmt.Printf("  %-16s %s\n", keyStyle.Render("Command:"), strings.Join(found.Command, " "))
			}
			if len(found.Env) > 0 {
				fmt.Printf("  %-16s\n", keyStyle.Render("Environment:"))
				for k, v := range found.Env {
					fmt.Printf("    %s=%s\n", k, v)
				}
			}
			fmt.Println()
			return nil
		},
	}
	infoCmd.Flags().BoolVar(&infoJSON, "json", false, "Output service details in JSON format")

	restartCmd := &cobra.Command{
		Use:   "restart [service-name...]",
		Short: "Restart registered service(s) inside the workspace container",
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, err := resolveWorkspaceServices(wsRoot)
			if err != nil {
				return err
			}
			prof, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			byName := make(map[string]ResolvedService, len(svcs))
			for _, s := range svcs {
				byName[s.Name] = s
			}
			targets := args
			if len(targets) == 0 {
				for _, s := range svcs {
					if s.Enabled {
						targets = append(targets, s.Name)
					}
				}
			}
			for _, name := range targets {
				svc, ok := byName[name]
				if !ok {
					return fmt.Errorf("service %q is not configured", name)
				}
				fmt.Printf("[ws] Restarting service %s...\n", name)
				_ = stopSingleService(host, prof.ContainerName, svc)
				if err := startSingleService(wsRoot, flagProfile, svc); err != nil {
					return fmt.Errorf("restarting service %s: %w", name, err)
				}
			}
			printServiceStatusTable(svcs, host, prof.ContainerName, true)
			return nil
		},
	}

	var checkJSON bool
	var checkFormat string
	checkCmd := &cobra.Command{
		Use:     "check [service-name...]",
		Aliases: []string{"test"},
		Short:   "Run live health probes (HTTP, SSH banner, TCP socket) against workspace services",
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, err := resolveWorkspaceServices(wsRoot)
			if err != nil {
				return err
			}
			if len(svcs) == 0 {
				fmt.Println("[ws] No services configured.")
				return nil
			}
			prof, host, _ := resolveContext(wsRoot, nil)
			cName := ""
			var activeHost *runtime.HostInfo
			if prof != nil {
				cName = prof.ContainerName
				if host != nil {
					if st, sErr := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, cName); sErr == nil && st.Running {
						activeHost = host
					}
				}
			}

			byName := make(map[string]ResolvedService, len(svcs))
			for _, s := range svcs {
				byName[s.Name] = s
			}
			var targets []ResolvedService
			if len(args) > 0 {
				for _, name := range args {
					svc, ok := byName[name]
					if !ok {
						return fmt.Errorf("service %q not found in workspace", name)
					}
					targets = append(targets, svc)
				}
			} else {
				for _, s := range svcs {
					if s.Enabled {
						targets = append(targets, s)
					}
				}
			}

			var results []services.ServiceCheckResult
			for _, svc := range targets {
				results = append(results, services.CheckServiceHealth(activeHost, cName, svc))
			}

			if checkJSON || checkFormat == "json" {
				data, mErr := json.MarshalIndent(results, "", "  ")
				if mErr != nil {
					return mErr
				}
				fmt.Println(string(data))
				return nil
			}

			headerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
			goodStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#04B575"))
			badStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FF5F87"))

			fmt.Println()
			fmt.Println(headerStyle.Render(fmt.Sprintf("Module Health Check (%s):", cName)))
			fmt.Printf("  %-12s  %-16s  %-8s  %-10s  %-32s  %s\n", "HEALTH", "MODULE", "PROBE", "LATENCY", "ENDPOINT", "DETAILS")
			for _, r := range results {
				badge := badStyle.Render("✗ FAIL")
				if r.Healthy {
					badge = goodStyle.Render("✓ PASS")
				}
				pad := 14 - lipgloss.Width(badge)
				if pad < 2 {
					pad = 2
				}
				lat := fmt.Sprintf("%dms", r.LatencyMs)
				fmt.Printf("  %s%s%-16s  %-8s  %-10s  %-32s  %s\n",
					badge, strings.Repeat(" ", pad), r.Name, r.ProbeType, lat, r.Target, r.Detail)
			}
			fmt.Println()
			return nil
		},
	}
	checkCmd.Flags().BoolVarP(&checkJSON, "json", "j", false, "Output health check results in JSON format")
	checkCmd.Flags().StringVar(&checkFormat, "format", "", "Output format (json)")

	serviceCmd.AddCommand(listCmd, startCmd, stopCmd, restartCmd, logsCmd, infoCmd, checkCmd)
	return serviceCmd
}

// streamServiceLog inspects or streams log output for a named background service inside the container.
func streamServiceLog(wsRoot, profileName, serviceName string, tailLines int, follow bool) error {
	var profArgs []string
	if profileName != "" {
		profArgs = []string{profileName}
	}
	prof, host, err := resolveContext(wsRoot, profArgs)
	if err != nil {
		return err
	}
	logFile := fmt.Sprintf("/tmp/ws-svc-%s.log", serviceName)
	checkScript := fmt.Sprintf("if [ ! -f %s ]; then echo \"No log file found for service '%s' at %s (has it been started?)\" >&2; exit 1; fi",
		logFile, serviceName, logFile)
	cCheck := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, "exec", prof.ContainerName, "sh", "-c", checkScript)
	cCheck.Stdout = os.Stdout
	cCheck.Stderr = os.Stderr
	if err := cCheck.Run(); err != nil {
		return err
	}

	tailCmd := []string{"tail", "-n", fmt.Sprintf("%d", tailLines)}
	if follow {
		tailCmd = append(tailCmd, "-f")
	}
	tailCmd = append(tailCmd, logFile)

	execArgs := append([]string{"exec", prof.ContainerName}, tailCmd...)
	c := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, execArgs...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Stdin = os.Stdin
	return c.Run()
}
