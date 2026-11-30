//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// setSysProcAttr 让子进程独立成会话，控制台重启时不会连带杀掉 magpie。
func setSysProcAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}
