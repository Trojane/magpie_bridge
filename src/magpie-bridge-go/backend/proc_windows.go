//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// setSysProcAttr 在 Windows 上把子进程放到新的进程组，控制台的 Ctrl+C 不会传给它。
func setSysProcAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP
}
