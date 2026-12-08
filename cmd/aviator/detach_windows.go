//go:build windows

package main

import "syscall"

// detachedProcess is Win32's DETACHED_PROCESS, which syscall doesn't define.
const detachedProcess = 0x00000008

func detachedProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
}
