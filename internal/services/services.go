package services

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ws/internal/config"
	wslua "ws/internal/lua"
	"ws/internal/module"
	"ws/internal/runtime"
)

// ResolvedService holds a unified service definition from config.toml or ws.lua.
type ResolvedService struct {
	Name            string            `json:"name"`
	Description     string            `json:"description,omitempty"`
	Command         []string          `json:"command"`
	TemplateCommand []string          `json:"-"`
	Env             map[string]string `json:"env,omitempty"`
	TemplateEnv     map[string]string `json:"-"`
	WorkDir         string            `json:"work_dir,omitempty"`
	Port            string            `json:"port,omitempty"`
	Protocol        string            `json:"protocol,omitempty"`
	Exposure        string            `json:"exposure,omitempty"`
	AccessURL       string            `json:"access_url,omitempty"`
	HealthURL       string            `json:"health_url,omitempty"`
	DataPaths       []string          `json:"data_paths,omitempty"`
	Enabled         bool              `json:"enabled"`
	Running         bool              `json:"running,omitempty"`
}

// CleanDescription strips redundant trailing port annotations such as " (:3084)", " (:{{port}})", or " (port: 8084)".
func CleanDescription(desc string) string {
	d := strings.TrimSpace(desc)
	if idx := strings.LastIndex(d, " (:"); idx != -1 && strings.HasSuffix(d, ")") {
		return strings.TrimSpace(d[:idx])
	}
	if idx := strings.LastIndex(d, " (port:"); idx != -1 && strings.HasSuffix(d, ")") {
		return strings.TrimSpace(d[:idx])
	}
	return d
}

// CleanDesc returns the description stripped of any redundant trailing port annotations.
func (s ResolvedService) CleanDesc() string {
	return CleanDescription(s.Description)
}

// CalcAccessURL computes the user-accessible URL or connection string for a service.
func (s ResolvedService) CalcAccessURL() string {
	host := "127.0.0.1"
	if s.Exposure == "lan" {
		host = "0.0.0.0"
	}
	port := strings.TrimPrefix(s.Port, ":")
	if s.AccessURL != "" {
		out := strings.ReplaceAll(s.AccessURL, "{{bind_addr}}", host)
		out = strings.ReplaceAll(out, "{{port}}", port)
		return out
	}
	if port == "" {
		return ""
	}
	proto := strings.ToLower(strings.TrimSpace(s.Protocol))
	if proto == "" {
		proto = "http"
	}
	switch proto {
	case "http", "https":
		return fmt.Sprintf("%s://%s:%s/", proto, host, port)
	default:
		return fmt.Sprintf("%s://%s:%s", proto, host, port)
	}
}

// LoadStateMap loads .ws/state.json into a generic map.
func LoadStateMap(wsRoot string) map[string]any {
	data, err := os.ReadFile(filepath.Join(wsRoot, ".ws", "state.json"))
	if err != nil {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return map[string]any{}
	}
	return m
}

// StateEnabledSet returns a set of services selected during wizard/state setup.
func StateEnabledSet(state map[string]any) (map[string]bool, bool) {
	raw, ok := state["services"]
	if !ok {
		return nil, false
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	mods, _ := module.Discover("")
	set := make(map[string]bool, len(arr))
	for _, item := range arr {
		s := fmt.Sprintf("%v", item)
		set[s] = true
		if prefix := strings.SplitN(s, "-", 2)[0]; prefix != "" {
			set[prefix] = true
		}
		for modName, def := range mods {
			modPrefix := strings.SplitN(modName, "-", 2)[0]
			if modName == s || modPrefix == s {
				set[modName] = true
				set[modPrefix] = true
				for svcName := range def.Services {
					set[svcName] = true
				}
			}
		}
	}
	return set, true
}

// interpolateStr replaces {{port}}, {{exposure}}, {{bind_addr}}, and {{token}} in a string.
func interpolateStr(s, port, exposure, bindAddr, token string) string {
	out := strings.ReplaceAll(s, "{{port}}", port)
	out = strings.ReplaceAll(out, "{{exposure}}", exposure)
	out = strings.ReplaceAll(out, "{{bind_addr}}", bindAddr)
	out = strings.ReplaceAll(out, "{{token}}", token)
	return out
}

// ResolveWorkspaceServices loads services from config.toml (respecting profile scoping) and overlays any services from ws.lua.
func ResolveWorkspaceServices(wsRoot, profileName, configPath string) ([]ResolvedService, error) {
	cfg, err := config.Load(configPath, wsRoot)
	if err != nil {
		cfg = config.DefaultConfig()
	}
	_ = module.ApplyToConfig(wsRoot, cfg)
	wsToken := config.ReadWorkspaceToken(wsRoot)
	if wsToken == "" && wsRoot != "" {
		wsToken, _ = config.EnsureWorkspaceToken(wsRoot)
	}
	targetProfile := profileName

	servicesMap := cfg.Services
	if targetProfile != "" {
		if prof, pErr := cfg.Resolve(targetProfile); pErr == nil && len(prof.Services) > 0 {
			servicesMap = prof.Services
		}
	}

	// Whether the container publishes its ports instead of sharing the
	// host's network decides where services must listen: a published port
	// is forwarded to the container's interface address, so a loopback bind
	// would be unreachable from the host. This mirrors the network
	// selection in runtime/builder.go — "host" only reaches the real host
	// on Linux; on other hosts it shares the engine VM's stack and the
	// configured ports are published instead.
	netMode := cfg.Defaults.NetworkMode
	ports := cfg.Defaults.Ports
	profName := targetProfile
	if profName == "" {
		profName = cfg.DefaultProfile
	}
	if prof, pErr := cfg.Resolve(profName); pErr == nil {
		if prof.NetworkMode != "" {
			netMode = prof.NetworkMode
		}
		if len(prof.Ports) > 0 {
			ports = prof.Ports
		}
	}
	if netMode == "" {
		netMode = "host"
	}
	publishPorts := netMode != "host" || (goruntime.GOOS != "linux" && len(ports) > 0)

	state := LoadStateMap(wsRoot)
	enabledSet, hasBootstrapSelection := StateEnabledSet(state)

	// Load Lua services once so both the TOML loop (which needs the complete
	// service-name set to distinguish a module's primary service from its
	// sub-services) and the overlay below see the same definitions.
	var luaEngine *wslua.Engine
	if wslua.HasWorkspaceScript(wsRoot) {
		luaEngine = wslua.NewEngine(wsRoot, wslua.ContextCallbacks{})
		defer luaEngine.Close()
		if err := luaEngine.LoadExtensions(); err != nil {
			luaEngine = nil
		}
	}
	knownNames := make(map[string]bool, len(servicesMap))
	for name := range servicesMap {
		knownNames[name] = true
	}
	if luaEngine != nil {
		for name := range luaEngine.Services {
			knownNames[name] = true
		}
	}

	byName := make(map[string]ResolvedService)

	// 1. Load declarative TOML services
	for name, sc := range servicesMap {
		enabled := true
		if sc.AutoStart != nil {
			enabled = *sc.AutoStart
		}
		if hasBootstrapSelection {
			prefix := strings.SplitN(name, "-", 2)[0]
			if sc.AutoStart != nil && !*sc.AutoStart {
				enabled = enabledSet[name]
			} else {
				enabled = enabledSet[name] || enabledSet[prefix]
			}
		}
		if cfg.Modules != nil {
			if mc, ok := cfg.Modules[name]; ok && mc.Enabled != nil {
				enabled = *mc.Enabled
			}
		}
		port := sc.Port
		cmdSlice := append([]string{}, config.CommandSlice(sc.Command)...)
		envMap := make(map[string]string, len(sc.Env))
		for k, v := range sc.Env {
			envMap[k] = v
		}
		// Apply dynamic port overrides from state.json if present. A
		// module-level key (e.g. borg_port, forgejo_port) also applies to the
		// module's primary service when that service has a longer name
		// (borg-sshd), but never to a sub-service of a module that has its
		// own primary service (forgejo-runner must not inherit forgejo_port).
		statePort := ""
		prefix := strings.SplitN(name, "-", 2)[0]
		portKeys := []string{name + "_port", "service_" + name + "_port"}
		if name == prefix || !knownNames[prefix] {
			portKeys = append(portKeys, prefix+"_port", "service_"+prefix+"_port")
		}
		for _, key := range portKeys {
			if v, ok := state[key].(string); ok && v != "" {
				statePort = v
				break
			}
		}
		if statePort != "" {
			port = statePort
			for i := range cmdSlice {
				if i > 0 && (cmdSlice[i-1] == "-p" || cmdSlice[i-1] == "--port") {
					cmdSlice[i] = statePort
				}
			}
		}
		exp := sc.Exposure
		if exp == "" && cfg.Modules != nil {
			if mc, ok := cfg.Modules[name]; ok && mc.Exposure != "" {
				exp = mc.Exposure
			}
		}
		if exp == "" {
			exp = cfg.Security.DefaultExposure
			if exp == "" {
				exp = "localhost"
			}
		}
		bindAddr := sc.BindIP
		if bindAddr == "" {
			bindAddr = "127.0.0.1"
			if exp == "lan" || publishPorts {
				bindAddr = "0.0.0.0"
			}
		}
		cleanPort := strings.TrimPrefix(port, ":")
		tmplCmd := make([]string, len(cmdSlice))
		for i := range cmdSlice {
			tmplCmd[i] = strings.ReplaceAll(strings.ReplaceAll(cmdSlice[i], "{{exposure}}", exp), "{{token}}", wsToken)
			cmdSlice[i] = interpolateStr(cmdSlice[i], cleanPort, exp, bindAddr, wsToken)
		}
		tmplEnv := make(map[string]string, len(envMap))
		for k, v := range envMap {
			tmplEnv[k] = strings.ReplaceAll(strings.ReplaceAll(v, "{{exposure}}", exp), "{{token}}", wsToken)
			envMap[k] = interpolateStr(v, cleanPort, exp, bindAddr, wsToken)
		}
		envMap["WS_BIND_ADDR"] = bindAddr
		envMap["WS_EXPOSURE"] = exp
		if wsToken != "" {
			envMap["WS_AUTH_TOKEN"] = wsToken
		}

		svc := ResolvedService{
			Name:            name,
			Description:     sc.Description,
			Command:         cmdSlice,
			TemplateCommand: tmplCmd,
			Env:             envMap,
			TemplateEnv:     tmplEnv,
			WorkDir:         sc.WorkDir,
			Port:            port,
			Protocol:        sc.Protocol,
			Exposure:        exp,
			AccessURL:       interpolateStr(sc.AccessURL, cleanPort, exp, bindAddr, wsToken),
			HealthURL:       interpolateStr(sc.HealthURL, cleanPort, exp, bindAddr, wsToken),
			DataPaths:       append([]string{}, sc.DataPaths...),
			Enabled:         enabled,
		}
		svc.AccessURL = svc.CalcAccessURL()
		byName[name] = svc
	}

	// 2. Overlay Lua services (loaded above)
	if luaEngine != nil {
		for name, ls := range luaEngine.Services {
			existing, exists := byName[name]
			port := existing.Port
			exp := existing.Exposure
			if exp == "" && cfg.Modules != nil {
				if mc, ok := cfg.Modules[name]; ok && mc.Exposure != "" {
					exp = mc.Exposure
				}
			}
			if exp == "" {
				exp = cfg.Security.DefaultExposure
				if exp == "" {
					exp = "localhost"
				}
			}
			bindAddr := "127.0.0.1"
			if exp == "lan" || publishPorts {
				bindAddr = "0.0.0.0"
			}
			cleanPort := strings.TrimPrefix(port, ":")
			tmplCmd := make([]string, len(ls.Command))
			cmdSlice := make([]string, len(ls.Command))
			for i, c := range ls.Command {
				tmplCmd[i] = strings.ReplaceAll(strings.ReplaceAll(c, "{{exposure}}", exp), "{{token}}", wsToken)
				cmdSlice[i] = interpolateStr(c, cleanPort, exp, bindAddr, wsToken)
			}
			tmplEnv := make(map[string]string, len(ls.Env))
			envMap := make(map[string]string, len(ls.Env)+3)
			for k, v := range ls.Env {
				tmplEnv[k] = strings.ReplaceAll(strings.ReplaceAll(v, "{{exposure}}", exp), "{{token}}", wsToken)
				envMap[k] = interpolateStr(v, cleanPort, exp, bindAddr, wsToken)
			}
			envMap["WS_BIND_ADDR"] = bindAddr
			envMap["WS_EXPOSURE"] = exp
			if wsToken != "" {
				envMap["WS_AUTH_TOKEN"] = wsToken
			}

			svcEnabled := !exists || existing.Enabled
			if cfg.Modules != nil {
				if mc, ok := cfg.Modules[name]; ok && mc.Enabled != nil {
					svcEnabled = *mc.Enabled
				}
			}
			svc := ResolvedService{
				Name:            name,
				Description:     ls.Description,
				Command:         cmdSlice,
				TemplateCommand: tmplCmd,
				Env:             envMap,
				TemplateEnv:     tmplEnv,
				WorkDir:         ls.WorkDir,
				Port:            port,
				Protocol:        existing.Protocol,
				Exposure:        exp,
				AccessURL:       existing.AccessURL,
				HealthURL:       existing.HealthURL,
				DataPaths:       existing.DataPaths,
				Enabled:         svcEnabled,
			}
			svc.AccessURL = svc.CalcAccessURL()
			byName[name] = svc
		}
	}

	var names []string
	for k := range byName {
		names = append(names, k)
	}
	sort.Strings(names)

	var out []ResolvedService
	for _, n := range names {
		out = append(out, byName[n])
	}
	return out, nil
}

// IsServiceRunning checks inside the running container if the service process is alive,
// and if the service exposes a TCP port, requires the port to be bound or the process to be actively running.
func IsServiceRunning(host *runtime.HostInfo, containerName string, svc ResolvedService) bool {
	procAlive := runtime.IsServiceRunning(host, containerName, svc.Name, svc.Command)
	if svc.Port != "" {
		if IsHostPortBound(svc.Port) && procAlive {
			return true
		}
		return false
	}
	return procAlive
}

// IsHostPortBound checks if a TCP port is currently listening on localhost.
func IsHostPortBound(port string) bool {
	if port == "" {
		return false
	}
	p := strings.TrimPrefix(port, ":")
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", p), 120*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return true
	}
	return false
}

// ServiceCheckResult holds the diagnostic outcome of a live service health check.
type ServiceCheckResult struct {
	Name      string `json:"name"`
	Healthy   bool   `json:"healthy"`
	Running   bool   `json:"running"`
	ProbeType string `json:"probe_type"`
	Target    string `json:"target"`
	LatencyMs int64  `json:"latency_ms"`
	Detail    string `json:"detail"`
}

// CheckServiceHealth performs a live protocol-aware health probe (HTTP, SSH banner, TCP socket, or process check).
func CheckServiceHealth(host *runtime.HostInfo, containerName string, svc ResolvedService) ServiceCheckResult {
	start := time.Now()
	port := strings.TrimPrefix(svc.Port, ":")
	running := false
	if host != nil && containerName != "" {
		running = runtime.IsServiceRunning(host, containerName, svc.Name, svc.Command)
	}

	res := ServiceCheckResult{
		Name:    svc.Name,
		Running: running,
	}

	proto := strings.ToLower(strings.TrimSpace(svc.Protocol))

	// 1. Daemon-only service (no port and no explicit health_url)
	if port == "" && svc.HealthURL == "" {
		res.ProbeType = "process"
		res.Target = "container:" + svc.Name
		res.LatencyMs = time.Since(start).Milliseconds()
		if running {
			res.Healthy = true
			res.Detail = "daemon process active"
		} else if !svc.Enabled {
			res.Detail = "disabled"
		} else {
			res.Detail = readServiceFailureHint(host, containerName, svc)
		}
		return res
	}

	// 2. SSH protocol probe
	if proto == "ssh" {
		addr := net.JoinHostPort("127.0.0.1", port)
		res.ProbeType = "ssh"
		res.Target = "ssh://" + addr
		conn, err := net.DialTimeout("tcp", addr, 1500*time.Millisecond)
		res.LatencyMs = time.Since(start).Milliseconds()
		if err != nil {
			res.Detail = readServiceFailureHint(host, containerName, svc)
			return res
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		banner, _ := bufio.NewReader(conn).ReadString('\n')
		banner = strings.TrimSpace(banner)
		res.Healthy = true
		res.Running = true
		if banner != "" {
			res.Detail = banner
		} else {
			res.Detail = "TCP open"
		}
		return res
	}

	// 3. Raw TCP protocol probe
	if proto == "tcp" {
		addr := net.JoinHostPort("127.0.0.1", port)
		res.ProbeType = "tcp"
		res.Target = "tcp://" + addr
		conn, err := net.DialTimeout("tcp", addr, 1500*time.Millisecond)
		res.LatencyMs = time.Since(start).Milliseconds()
		if err != nil {
			res.Detail = readServiceFailureHint(host, containerName, svc)
			return res
		}
		_ = conn.Close()
		res.Healthy = true
		res.Running = true
		res.Detail = "TCP socket listening"
		return res
	}

	// 4. HTTP probe (explicit health_url or default http://127.0.0.1:<port>/)
	probeURL := strings.ReplaceAll(svc.HealthURL, "0.0.0.0:", "127.0.0.1:")
	if probeURL == "" {
		probeURL = fmt.Sprintf("http://127.0.0.1:%s/", port)
	}
	res.ProbeType = "http"
	res.Target = probeURL

	client := &http.Client{Timeout: 4 * time.Second}
	req, reqErr := http.NewRequest(http.MethodGet, probeURL, nil)
	if reqErr != nil {
		res.Detail = reqErr.Error()
		return res
	}
	if tok := svc.Env["WS_AUTH_TOKEN"]; tok != "" {
		req.Header.Set("X-WS-Token", tok)
	}
	resp, err := client.Do(req)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Detail = readServiceFailureHint(host, containerName, svc)
		return res
	}
	defer resp.Body.Close()

	// HTTP 200..399 or 401 (authenticated endpoints) indicate a live HTTP server
	if (resp.StatusCode >= 200 && resp.StatusCode < 400) || resp.StatusCode == http.StatusUnauthorized {
		res.Healthy = true
		res.Running = true
		res.Detail = fmt.Sprintf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	} else {
		res.Detail = fmt.Sprintf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return res
}

func readServiceFailureHint(host *runtime.HostInfo, containerName string, svc ResolvedService) string {
	if host == nil || containerName == "" {
		return "connection refused (container not running)"
	}
	logFile := fmt.Sprintf("/tmp/ws-svc-%s.log", svc.Name)
	bin := ""
	if len(svc.Command) > 0 {
		bin = filepath.Base(svc.Command[0])
	}
	script := fmt.Sprintf(
		"if [ -n %q ] && ! command -v %q >/dev/null 2>&1; then echo \"binary '%s' not installed in container\"; exit 0; fi; "+
			"if [ -s %s ]; then tail -n 1 %s; else echo \"service not listening\"; fi",
		bin, bin, bin, logFile, logFile,
	)
	var out bytes.Buffer
	c := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, "exec", containerName, "sh", "-c", script)
	c.Stdout = &out
	_ = c.Run()
	msg := strings.TrimSpace(out.String())
	if msg == "" {
		return "connection refused"
	}
	return msg
}

// EvictStalePortHolder terminates any stale user/container process holding the given port or service name on the host.
func EvictStalePortHolder(port, svcName string) bool {
	cleanPort := strings.TrimPrefix(port, ":")
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	selfPID := os.Getpid()
	ppidMap := make(map[int]int)
	var targets []int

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
						ppidMap[pid] = ppid
					}
				}
			}
		}
		matched := false
		if svcName != "" {
			if envBytes, err := os.ReadFile(filepath.Join("/proc", e.Name(), "environ")); err == nil {
				for _, kv := range strings.Split(string(envBytes), "\x00") {
					if kv == "WS_SERVICE_NAME="+svcName {
						matched = true
						break
					}
				}
			}
		}
		if matched {
			targets = append(targets, pid)
		}
	}

	for _, pid := range targets {
		if err := killPid(pid); err == syscall.EPERM {
			// Process is running as mapped root inside an older rootless userns container; kill its userns keeper parent
			if ppid := ppidMap[pid]; ppid > 1 && ppid != selfPID {
				_ = killPid(ppid)
			}
		}
	}
	if len(targets) > 0 && cleanPort != "" {
		for i := 0; i < 15; i++ {
			if !IsHostPortBound(cleanPort) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return len(targets) > 0 && !IsHostPortBound(cleanPort)
}

// StopSingleService terminates a background service inside the container and waits for it to release its port.
func StopSingleService(host *runtime.HostInfo, containerName string, svc ResolvedService) error {
	pidFile := fmt.Sprintf("/tmp/ws-svc-%s.pid", svc.Name)
	stopScript := fmt.Sprintf(
		"if [ -f %s ]; then "+
			"pid=$(cat %s 2>/dev/null); "+
			"if [ -n \"$pid\" ]; then "+
			"kill \"$pid\" 2>/dev/null || sudo kill \"$pid\" 2>/dev/null || true; "+
			"for _i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do "+
			"kill -0 \"$pid\" 2>/dev/null || break; sleep 0.1; "+
			"done; "+
			"kill -9 \"$pid\" 2>/dev/null || sudo kill -9 \"$pid\" 2>/dev/null || true; "+
			"fi; "+
			"rm -f %s; "+
			"fi; "+
			"for p in /proc/[0-9]*; do "+
			"p_id=${p#/proc/}; [ \"$p_id\" = \"$$\" ] && continue; "+
			"if tr '\\0' '\\n' < \"$p/environ\" 2>/dev/null | grep -qx \"WS_SERVICE_NAME=%s\"; then "+
			"kill \"$p_id\" 2>/dev/null || sudo kill \"$p_id\" 2>/dev/null || true; "+
			"sleep 0.2; "+
			"kill -9 \"$p_id\" 2>/dev/null || sudo kill -9 \"$p_id\" 2>/dev/null || true; "+
			"fi; "+
			"done",
		pidFile, pidFile, pidFile, svc.Name)
	var outBuf bytes.Buffer
	c := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, "exec", containerName, "sh", "-c", stopScript)
	c.Stdout = &outBuf
	c.Stderr = &outBuf
	return c.Run()
}
