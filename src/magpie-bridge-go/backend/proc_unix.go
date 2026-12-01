//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// setSysProcAttr 让子进程独立成会话，控制台重启时不会连带杀掉 magpie。
func setSysProcAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}

// interruptProcess 给一个「不是本次启动」的进程发 SIGINT，让它自己收尾退出。
// 控制台升级重启后，之前由它拉起的 magpie 就不在 m.cmd 里了，只能按 PID 找回来。
func interruptProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(syscall.SIGINT)
}

// killProcess 强杀指定 PID。
func killProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

// procExePath 返回进程的可执行文件路径。读不到（权限不足 / 进程已退出）时返回空串。
//
// 用途：控制台升级重启后，之前由它拉起的 magpie 不在 m.cmd 里了，只能靠
// 「这个进程的可执行文件是不是在鹊桥的版本目录下」来判断该不该由鹊桥管。
func procExePath(pid int) string {
	if pid <= 0 {
		return ""
	}
	p, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return ""
	}
	// 被删掉的旧版本会显示成 "<path> (deleted)"
	return strings.TrimSuffix(p, " (deleted)")
}

// procAlive 判断 PID 是否还存在。signal 0 不真的发信号，只做存在性检查。
func procAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}
