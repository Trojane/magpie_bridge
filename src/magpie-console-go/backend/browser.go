package main

import (
	"os/exec"
	"runtime"
)

// openBrowser 尽力打开默认浏览器；失败就算了，地址已经打印在日志里。
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if cmd == nil {
		return
	}
	_ = cmd.Start()
	go func() { _ = cmd.Wait() }()
}
