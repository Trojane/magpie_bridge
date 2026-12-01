//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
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

// procExeDeleted 判断进程的可执行文件是不是已经被删掉了（内核会在链接末尾
// 加 " (deleted)"）。卸载时选了「删除全部数据」却没停 magpie，就会留下这种
// 进程：路径还在字符串里，文件早就没了。
func procExeDeleted(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return false
	}
	return strings.HasSuffix(p, " (deleted)")
}

// procInfo 描述一个进程：PID 和它的可执行文件路径。
type procInfo struct {
	PID     int
	Exe     string
	Deleted bool // 可执行文件已被删除（内核在链接末尾标 " (deleted)"）
}

// listProcesses 列出当前所有进程的可执行文件路径。
//
// 用途：找「由鹊桥拉起、但程序文件已经被删掉」的残留 magpie。这种进程既不在
// m.cmd 里，也没有 gateway.json 可查（数据目录跟着一起被删了），只能扫 /proc。
func listProcesses() []procInfo {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	out := make([]procInfo, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		target, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		if err != nil {
			continue
		}
		deleted := strings.HasSuffix(target, " (deleted)")
		out = append(out, procInfo{
			PID:     pid,
			Exe:     strings.TrimSuffix(target, " (deleted)"),
			Deleted: deleted,
		})
	}
	return out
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
