//go:build !linux && !freebsd

package web

import "syscall"

// proxyProcAttr falls back to plain attributes where the kernel has no
// parent-death signal; the proxy's deferred child Kill still cleans up on
// normal exits.
func proxyProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{}
}
