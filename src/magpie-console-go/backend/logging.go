package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 日志系统有两个来源，前端「日志」页按前缀区分：
//
//	[MagpieConsole] 2006/01/02 15:04:05 [INFO] 控制台自己的日志（本文件产生）
//	[Magpie] 2026/11/30 09:30:48 masking: ...      magpie 自身的 app.log（原样透传）
//
// 两个来源都进同一个环形缓冲，按时间先后混排；SSE 推送也是同一个流。
// 这样用户在一个页面里就能看到「控制台做了什么」和「magpie 做了什么」的因果关系。

const (
	levelInfo  = "INFO"
	levelWarn  = "WARN"
	levelError = "ERROR"

	consolePrefix = "[MagpieConsole]"
	magpiePrefix  = "[Magpie]"

	// 环形缓冲保留的行数上限。前端还会自己截断，这里只防内存无限增长。
	logRingMax = 4000
	// 连续重复消息折叠：同一等级 + 同一正文连续出现时只记一条，收尾补计数。
	repeatMsgMax = 120
)

type logEntry struct {
	Text  string `json:"text"`
	Level string `json:"level"` // info | warn | error | raw
}

type logSink struct {
	mu      sync.Mutex
	stdout  io.Writer
	file    *os.File
	color   bool
	ring    []logEntry
	subs    map[chan struct{}]struct{}
	lastKey string
	lastMsg string
	repeats int
}

var logs = newLogSink()

func newLogSink() *logSink {
	return &logSink{subs: map[chan struct{}]struct{}{}}
}

// initFile 把日志同时写入 var/console.log，便于导出与重启后回看。
func (l *logSink) initFile(path string) {
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	l.mu.Lock()
	l.file = f
	l.mu.Unlock()
}

func (l *logSink) setStdout(w io.Writer) {
	l.mu.Lock()
	l.stdout = w
	l.mu.Unlock()
}

func (l *logSink) setColor(on bool) {
	l.mu.Lock()
	l.color = on
	l.mu.Unlock()
}

func (l *logSink) Write(p []byte) (int, error) {
	// 允许把任意字节当原始输出写进来（子进程 stdout 透传用）。
	l.raw(string(p))
	return len(p), nil
}

func (l *logSink) raw(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.appendLocked(logEntry{Text: text, Level: "raw"}, false)
}

func logInfo(format string, args ...any)  { logs.logf(levelInfo, format, args...) }
func logWarn(format string, args ...any)  { logs.logf(levelWarn, format, args...) }
func logError(format string, args ...any) { logs.logf(levelError, format, args...) }

func (l *logSink) logf(level, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	l.mu.Lock()
	defer l.mu.Unlock()

	key := level + "\x00" + msg
	if key == l.lastKey {
		l.repeats++
		return
	}
	if l.repeats > 0 {
		prev := l.lastKey
		l.flushRepeatLocked(prev)
	}
	l.lastKey = key
	l.lastMsg = msg
	l.repeats = 0

	line := fmt.Sprintf("%s %s [%s] %s", consolePrefix, time.Now().Format("2006/01/02 15:04:05"), level, msg)
	l.appendLocked(logEntry{Text: line, Level: strings.ToLower(level)}, true)
}

// flushRepeatLocked 在重复序列结束时补一条「重复了 N 次」。
func (l *logSink) flushRepeatLocked(prevKey string) {
	if l.repeats <= 0 {
		return
	}
	msg := l.lastMsg
	if r := []rune(msg); len(r) > repeatMsgMax {
		msg = string(r[:repeatMsgMax]) + "…"
	}
	line := fmt.Sprintf("%s %s [%s] (previous message repeated %d times) %s",
		consolePrefix, time.Now().Format("2006/01/02 15:04:05"), strings.ToUpper(strings.SplitN(prevKey, "\x00", 2)[0]), l.repeats, msg)
	l.appendLocked(logEntry{Text: line, Level: "info"}, true)
	l.repeats = 0
}

// flush 在进程退出前补上未收尾的重复计数。
func (l *logSink) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.repeats > 0 {
		l.flushRepeatLocked(l.lastKey)
	}
}

func (l *logSink) appendLocked(e logEntry, mirror bool) {
	l.ring = append(l.ring, e)
	if len(l.ring) > logRingMax {
		// 一次多裁一点，避免每行都做一次整体搬移。
		drop := len(l.ring) - logRingMax
		l.ring = append(l.ring[:0], l.ring[drop:]...)
	}
	if mirror {
		line := e.Text + "\n"
		if l.stdout != nil {
			fmt.Fprint(l.stdout, line)
		}
		if l.file != nil {
			fmt.Fprint(l.file, line)
		}
	}
	for ch := range l.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// snapshot 返回全部日志文本（已截断到 maxLen 字节，从头部截）。
func (l *logSink) snapshot(maxLen int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var b strings.Builder
	for _, e := range l.ring {
		b.WriteString(e.Text)
		if !strings.HasSuffix(e.Text, "\n") {
			b.WriteByte('\n')
		}
	}
	s := b.String()
	if maxLen > 0 && len(s) > maxLen {
		s = s[len(s)-maxLen:]
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
	}
	return s
}

func (l *logSink) subscribe() (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	l.mu.Lock()
	l.subs[ch] = struct{}{}
	l.mu.Unlock()
	return ch, func() {
		l.mu.Lock()
		delete(l.subs, ch)
		l.mu.Unlock()
	}
}

// tailMagpieLog 持续跟踪 magpie 的 app.log，把新增行转发到日志流。
// 用轮询而不是 fsnotify：日志文件会被 magpie 轮转/截断，轮询实现更省心，且
// 200ms 的延迟对「看日志」这个场景完全够用。
func tailMagpieLog(path string, stop <-chan struct{}) {
	if path == "" {
		return
	}
	var offset int64
	var partial string
	readNew := func() {
		fi, err := os.Stat(path)
		if err != nil || fi.IsDir() {
			return
		}
		if fi.Size() < offset {
			// 文件被截断（重启 / 轮转）
			offset = 0
			partial = ""
		}
		if fi.Size() == offset {
			return
		}
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return
		}
		buf := make([]byte, 64*1024)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				offset += int64(n)
				partial += string(buf[:n])
				for {
					i := strings.IndexByte(partial, '\n')
					if i < 0 {
						break
					}
					line := strings.TrimRight(partial[:i], "\r")
					partial = partial[i+1:]
					if strings.TrimSpace(line) == "" {
						continue
					}
					logs.mu.Lock()
					logs.appendLocked(logEntry{Text: magpiePrefix + " " + line, Level: classifyMagpieLine(line)}, false)
					logs.mu.Unlock()
				}
			}
			if err != nil {
				break
			}
		}
	}

	// 首次只读最后 200 行，避免把几 MB 的历史全部灌进缓冲。
	if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
		if f, err := os.Open(path); err == nil {
			const tailBytes = 128 * 1024
			start := fi.Size() - tailBytes
			if start < 0 {
				start = 0
			}
			f.Seek(start, io.SeekStart)
			buf := make([]byte, tailBytes+4096)
			n, _ := f.Read(buf)
			f.Close()
			chunk := string(buf[:n])
			if start > 0 {
				if i := strings.IndexByte(chunk, '\n'); i >= 0 {
					chunk = chunk[i+1:]
				}
			}
			lines := strings.Split(chunk, "\n")
			if len(lines) > 200 {
				lines = lines[len(lines)-200:]
			}
			logs.mu.Lock()
			for _, line := range lines {
				line = strings.TrimRight(line, "\r")
				if strings.TrimSpace(line) == "" {
					continue
				}
				logs.appendLocked(logEntry{Text: magpiePrefix + " " + line, Level: classifyMagpieLine(line)}, false)
			}
			logs.mu.Unlock()
			offset = fi.Size()
		}
	}

	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			readNew()
		}
	}
}

// classifyMagpieLine 给 magpie 的原始日志行猜一个级别。
// magpie 的日志没有级别标记，只能按关键词判断 —— 宁可少报 ERROR，也不要满屏红色。
// 注意顺序：像「stopped waiting for the local masking model: context deadline exceeded」
// 这种自带兜底的降级信息，虽然字面上有 deadline exceeded，实际只是 WARN。
func classifyMagpieLine(line string) string {
	low := strings.ToLower(line)
	switch {
	case strings.Contains(low, "stopped waiting"), strings.Contains(low, "fell back"),
		strings.Contains(low, "falling back"), strings.Contains(low, "warn"),
		strings.Contains(low, "retry"), strings.Contains(low, "retried"),
		strings.Contains(low, "timeout"), strings.Contains(low, "429"),
		strings.Contains(low, "rate limit"):
		return "warn"
	case strings.Contains(low, "panic"), strings.Contains(low, "fatal"),
		strings.Contains(low, " failed"), strings.Contains(low, "error"),
		strings.Contains(low, "unauthorized"), strings.Contains(low, "deadline exceeded"):
		return "error"
	default:
		return "info"
	}
}
