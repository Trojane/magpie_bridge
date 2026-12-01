package main

import "os/exec"

// openBrowser 尽力打开默认浏览器；失败就算了，地址已经打印在日志里。
// 只考虑飞牛 OS（Linux），用 xdg-open。
func openBrowser(url string) {
	cmd := exec.Command("xdg-open", url)
	if err := cmd.Start(); err != nil {
		return
	}
	go func() { _ = cmd.Wait() }()
}
