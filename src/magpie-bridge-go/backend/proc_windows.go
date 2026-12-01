//go:build windows

package main

// 这个文件只为本机开发保留：控制台的目标平台是飞牛 OS（Linux），正式构建
// 交叉编译到 linux/amd64，走 proc_unix.go。但开发机是 Windows，删掉它
// `go build` 就跑不起来，所以留着，行为与 Unix 版对齐。

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// setSysProcAttr 在 Windows 上把子进程放到新的进程组，控制台的 Ctrl+C 不会传给它。
func setSysProcAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP
}

// interruptProcess 在 Windows 上没有 SIGINT 可用，只能直接结束进程。
// magpie 在 Windows 上是桌面程序，被结束时会自己把 gateway.json 之类的状态落盘。
func interruptProcess(pid int) error {
	return killProcess(pid)
}

// killProcess 强杀指定 PID。
func killProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

const processQueryLimitedInformation = 0x1000

var (
	modkernel32                   = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcess               = modkernel32.NewProc("OpenProcess")
	procQueryFullProcessImageName = modkernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle               = modkernel32.NewProc("CloseHandle")
)

// openProcess 用最小权限打开进程句柄，失败返回 0。
func openProcess(pid int) uintptr {
	h, _, _ := procOpenProcess.Call(
		uintptr(processQueryLimitedInformation),
		0,
		uintptr(uint32(pid)),
	)
	return h
}

// procExePath 返回进程的可执行文件完整路径，读不到返回空串。
//
// 用途同 Unix 版：控制台重启后要靠「可执行文件在不在鹊桥的版本目录下」
// 判断这个 magpie 该不该归自己管。
func procExePath(pid int) string {
	if pid <= 0 {
		return ""
	}
	h := openProcess(pid)
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)

	buf := make([]uint16, syscall.MAX_LONG_PATH)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageName.Call(
		h,
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

// procExeDeleted 判断进程的可执行文件是不是已经被删掉了。
//
// Linux 上内核会在 /proc/<pid>/exe 末尾加 " (deleted)"；Windows 上文件被删时
// 通常无法再打开/读取，等同于「读不到路径」。两种情况都返回 true。
func procExeDeleted(pid int) bool {
	if pid <= 0 {
		return false
	}
	return procExePath(pid) == ""
}

// procInfo 描述一个进程：PID 和它的可执行文件路径。
type procInfo struct {
	PID     int
	Exe     string
	Deleted bool // 可执行文件已被删除
}

// listProcesses 在 Windows 上返回空表：开发机不需要「扫残留进程」这套逻辑
// （它靠 /proc，Windows 没有）。正式构建走 proc_unix.go。
func listProcesses() []procInfo {
	return nil
}

// procAlive 判断 PID 是否还存在。
func procAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h := openProcess(pid)
	if h == 0 {
		return false
	}
	procCloseHandle.Call(h)
	return true
}
