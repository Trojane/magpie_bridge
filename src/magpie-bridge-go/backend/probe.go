package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// tailBuffer 保存最近的一段进程输出，用来在「启动后立刻退出」时把真正的
// 失败原因（比如 error while loading shared libraries）带回给前端。
// 只留尾部：magpie 启动日志很长，真正有用的错误通常在最后几行。
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func newTailBuffer(max int) *tailBuffer {
	if max <= 0 {
		max = 8 << 10
	}
	return &tailBuffer{max: max}
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-t.max:]...)
	}
	t.mu.Unlock()
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// lastLines 取末尾若干非空行，用于错误提示。
func (t *tailBuffer) lastLines(n int) string {
	s := strings.TrimSpace(t.String())
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " / ")
}

// probeBinary 跑一次 `<bin> --version`，确认这个可执行文件在本机能起来。
// 返回它打印的内容（成功或失败都返回，便于展示原因）。
func probeBinary(bin string) (string, error) {
	return probeBinaryEnv(bin, nil)
}

// probeBinaryEnv 同 probeBinary，但允许补充环境变量。magpie 用
// os.UserConfigDir()（$XDG_CONFIG_HOME 或 ~/.config）定位数据目录，首次运行可能
// 在那里创建一堆文件，所以探活时最好把它指到控制台实际用的数据目录。
func probeBinaryEnv(bin string, extraEnv []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	text := strings.TrimSpace(out.String())
	if len(text) > 600 {
		text = text[:600]
	}
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		return text, fmt.Errorf("%s", text)
	}
	return text, nil
}
