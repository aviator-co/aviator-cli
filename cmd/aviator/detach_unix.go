//go:build !windows

package main

import "syscall"

// detachedProcAttr puts the child in its own session, so it outlives the hook
// when the agent kills the hook's process group.
func detachedProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
