//go:build linux || freebsd

package web

import "syscall"

// proxyProcAttr asks the kernel to kill the proxied module child if the ws
// proxy itself dies, so no orphaned upstream outlives its listener.
func proxyProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
