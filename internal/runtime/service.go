package runtime

import (
	"fmt"
	"strings"
)

// IsServiceRunning checks inside the running container if the service PID is alive
// and matches WS_SERVICE_NAME in /proc/$pid/environ or an executable referenced in cmdSlice.
func IsServiceRunning(host *HostInfo, containerName, svcName string, cmdSlice []string) bool {
	if host == nil || containerName == "" || len(cmdSlice) == 0 {
		return false
	}
	pidFile := fmt.Sprintf("/tmp/ws-svc-%s.pid", svcName)
	fullCmd := strings.Join(cmdSlice, " ")

	checkScript := fmt.Sprintf(
		"if [ -f %s ]; then pid=$(cat %s 2>/dev/null); "+
			"if [ -n \"$pid\" ] && [ \"$pid\" -gt 1 ] 2>/dev/null && kill -0 \"$pid\" 2>/dev/null; then "+
			"if [ -r \"/proc/$pid/environ\" ] && tr '\\0' '\\n' < \"/proc/$pid/environ\" 2>/dev/null | grep -qx \"WS_SERVICE_NAME=%s\"; then exit 0; fi; "+
			"cmdline=$(tr '\\0' ' ' < \"/proc/$pid/cmdline\" 2>/dev/null); "+
			"case \"$cmdline\" in *\"--name %s \"*) exit 0 ;; esac; "+
			"argv0=$(tr '\\0' '\\n' < \"/proc/$pid/cmdline\" 2>/dev/null | head -n 1); "+
			"bin=$(basename \"$argv0\" 2>/dev/null); "+
			"if [ -n \"$bin\" ] && printf '%%s' %q | grep -qF \"$bin\"; then exit 0; fi; "+
			"fi; fi; exit 1",
		pidFile, pidFile, svcName, svcName, fullCmd,
	)
	c := RuntimeCmd(host.RuntimeBin, host.RuntimeName, "exec", containerName, "sh", "-c", checkScript)
	return c.Run() == nil
}
