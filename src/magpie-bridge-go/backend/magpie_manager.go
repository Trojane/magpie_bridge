package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// MagpieProcess 管理 magpie 网关进程：探测是否在跑、启动、停止、重启。
//
// 重要设计取舍：控制台**不托管** magpie 的生命周期作为唯一方式。
// magpie 可能由用户手动 `magpie` 启动、由桌面版托盘常驻、或由 systemd 管理；
// 控制台只做「尽力而为」：能通过 HTTP 连上就算运行中，连不上时才允许用配置里的
// 命令去拉起它。这样控制台自身故障不会把用户的 magpie 弄挂。

type MagpieStatus struct {
	Running   bool       `json:"running"`
	Managed   bool       `json:"managed"`   // 是否由控制台启动
	PID       int        `json:"pid"`
	Version   string     `json:"version"`
	Serves    string     `json:"serves"`
	Window    bool       `json:"window"`
	Models    int        `json:"models"`
	MCPHub    bool       `json:"mcpHub"`
	Port      int        `json:"port"`      // magpie 网关端口
	WebURL    string     `json:"webUrl"`    // magpie 自己的网页界面（控制台内嵌的子路径）
	StartedAt *time.Time `json:"startedAt"`
	UptimeSec int64      `json:"uptimeSec"`
	Error     string     `json:"error,omitempty"`
	// 控制台自身
	ConsolePID      int     `json:"consolePid"`
	ConsoleUptimeSec int64  `json:"consoleUptimeSec"`
	ConsoleVersion  string  `json:"consoleVersion"`
	CPUPercent      float64 `json:"cpuPercent"`
	MemUsedMB       float64 `json:"memUsedMB"`
	MemTotalMB      float64 `json:"memTotalMb"`
	Hostname        string  `json:"hostname"`
}

type MagpieManager struct {
	store  *ConfigStore
	client *MagpieClient
	mu     sync.Mutex
	cmd    *exec.Cmd
	// 由控制台启动时记下启动时间，用于算运行时长
	startedAt time.Time
	consoleStart time.Time
	lastErr   string
	subs      map[chan struct{}]struct{}
	subsMu    sync.Mutex
}

var magpieMgr *MagpieManager

func newMagpieManager(store *ConfigStore, client *MagpieClient) *MagpieManager {
	return &MagpieManager{
		store:        store,
		client:       client,
		consoleStart: time.Now(),
		subs:         map[chan struct{}]struct{}{},
	}
}

func (m *MagpieManager) notify() {
	m.subsMu.Lock()
	defer m.subsMu.Unlock()
	for ch := range m.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (m *MagpieManager) subscribe() (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	m.subsMu.Lock()
	m.subs[ch] = struct{}{}
	m.subsMu.Unlock()
	return ch, func() {
		m.subsMu.Lock()
		delete(m.subs, ch)
		m.subsMu.Unlock()
	}
}

// Status 汇总当前状态。先走 HTTP 探活（最可靠），失败再看进程表。
func (m *MagpieManager) Status(ctx context.Context) MagpieStatus {
	cfg := m.store.Get()
	m.mu.Lock()
	managed := m.cmd != nil && m.cmd.Process != nil
	m.mu.Unlock()
	st := MagpieStatus{
		Port:             cfg.magpiePort(),
		Managed:          managed,
		ConsolePID:       os.Getpid(),
		ConsoleUptimeSec: int64(time.Since(m.consoleStart).Seconds()),
		ConsoleVersion:   consoleVersion,
	}
	host, _ := os.Hostname()
	st.Hostname = host

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	info, err := m.client.Info(ctx)
	if err == nil && info != nil {
		st.Running = true
		st.PID = info.PID
		st.Version = info.Version
		st.Serves = info.Serves
		st.Window = info.Window
		st.Models = info.Models
		st.MCPHub = info.MCPHub
		if t := procStartTime(info.PID); !t.IsZero() {
			up := time.Since(t)
			st.StartedAt = &t
			st.UptimeSec = int64(up.Seconds())
		} else if t := gatewayStartedAt(cfg.MagpieDataDir); !t.IsZero() {
			// 非 Linux 平台读不到 /proc，退回 magpie 自己写在 gateway.json 里的启动时间
			up := time.Since(t)
			st.StartedAt = &t
			st.UptimeSec = int64(up.Seconds())
		}
		st.CPUPercent = sysCPU.sample()
		st.MemUsedMB = procRSSMB(info.PID)
		_, st.MemTotalMB = readMemInfo()
		m.mu.Lock()
		m.lastErr = ""
		m.mu.Unlock()
		return st
	}

	// HTTP 不通：把错误记下来，供概览页显示「为什么连不上」。
	st.Error = "无法连接 magpie 网关：" + err.Error()
	m.mu.Lock()
	m.lastErr = st.Error
	m.mu.Unlock()
	return st
}

// magpieEnv 是控制台拉起 magpie 时额外注入的环境变量：
// XDG_CONFIG_HOME 把 magpie 的数据目录钉到用户设置的那个（magpie 用
// os.UserConfigDir() 定位数据目录，即 <XDG_CONFIG_HOME>/magpie）；MAGPIE_ADDR
// 把「网关」绑到用户设置的端口（回环，免密）；MAGPIE_WEB_KEY 让 magpie 网页版
// 用固定密钥（否则每次重启换 key，控制台反代时带不上 cookie）。
//
// 这里曾经注入 MAGPIE_CONFIG，但 magpie 根本没有这个环境变量（实测被静默
// 忽略，magpie 照旧读写 ~/.config/magpie），所以改成 XDG_CONFIG_HOME：
// Windows 上 magpie 也认它（实测 <XDG>/magpie 下会出现 settings.json、
// gateway.json 等）。见 Config.magpieXDGDir。
func magpieEnv(cfg Config) []string {
	env := make([]string, 0, 6)
	if xdg := cfg.magpieXDGDir(); xdg != "" {
		env = append(env, "XDG_CONFIG_HOME="+xdg)
	}
	// 网关端口与网页端口是分开的：MAGPIE_ADDR 指定网关，--addr 指定网页。
	env = append(env, "MAGPIE_ADDR="+cfg.magpieAddr())
	if cfg.MagpieKey != "" {
		env = append(env, "MAGPIE_WEB_KEY="+cfg.MagpieKey)
	}
	// magpie 是 Go 程序，走 http.ProxyFromEnvironment：给它设代理就靠这两个变量。
	// 它没有 MAGPIE_PROXY 之类的专用变量（实测二进制里不存在）。
	// 只设 MagpieProxy 时才注入；空表示跟随系统环境变量，不覆盖。
	if p := strings.TrimSpace(cfg.MagpieProxy); p != "" {
		env = append(env, "HTTP_PROXY="+p, "HTTPS_PROXY="+p)
	}
	return env
}

// Start 用配置里的可执行文件与参数拉起 magpie。
func (m *MagpieManager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cmd != nil && m.cmd.Process != nil {
		if err := m.cmd.Process.Signal(os.Signal(nil)); err == nil {
			return errors.New("magpie 已经在运行")
		}
	}

	cfg := m.store.Get()
	bin := cfg.MagpieBin
	if bin == "" {
		return errMagpieNotFound
	}
	if fi, err := os.Stat(bin); err != nil || fi.IsDir() {
		return fmt.Errorf("magpie 可执行文件不存在：%s", bin)
	}
	// magpie 的数据目录只能是 <XDG_CONFIG_HOME>/magpie 这个形状：它自己用
	// os.UserConfigDir() 拼路径，没有「直接指定数据目录」的开关。用户把目录改成
	// 别的名字时，magpie 仍会读写默认目录，控制台读到的用量/设置就和 magpie 对不上，
	// 所以这里明确提醒一句，而不是让用户对着一堆 undefined 猜。
	if cfg.magpieXDGDir() == "" && cfg.MagpieDataDir != "" {
		logWarn("magpie 数据目录 %s 不是以 magpie 结尾，magpie 会使用它自己的默认目录；建议改回 ~/.config/magpie", cfg.MagpieDataDir)
	}
	// 启动参数由端口推导：用户在设置里改了端口，这里必须跟着变，
	// 否则 magpie 仍然监听旧端口，而控制台去新端口探活，概览页就一直是「已停止」。
	args := cfg.magpieArgs()
	// 先探一次 --version：可执行文件起不来（缺动态库、架构不符）时能立刻
	// 把真正的原因（比如 libwebkit2gtk-4.1.so.0 not found）报给用户，
	// 而不是先回「已启动」再让进程悄悄退出。
	if out, err := probeBinaryEnv(bin, magpieEnv(cfg)); err != nil {
		return fmt.Errorf("magpie 无法运行（%s）：%s", bin, out)
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), magpieEnv(cfg)...)
	cmd.Dir = filepath.Dir(bin)
	// 子进程输出透传到日志流（RAW 级别），这样「日志」页能看到 magpie 的启动过程；
	// 同时留一份尾部，启动后立刻退出时用它补全错误信息。
	tail := newTailBuffer(8 << 10)
	out := io.MultiWriter(logs, tail)
	cmd.Stdout = out
	cmd.Stderr = out
	detachProcess(cmd)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 magpie 失败: %w", err)
	}
	m.cmd = cmd
	m.startedAt = time.Now()
	logInfo("已启动 magpie（pid %d）", cmd.Process.Pid)
	m.notify()

	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		if m.cmd == cmd {
			m.cmd = nil
		}
		m.mu.Unlock()
		if err != nil {
			if detail := tail.lastLines(3); detail != "" {
				logWarn("magpie 进程退出：%v（%s）", err, detail)
			} else {
				logWarn("magpie 进程退出：%v", err)
			}
		} else {
			logInfo("magpie 进程已退出")
		}
		m.notify()
	}()
	return nil
}

// Stop 停止 magpie。优先优雅信号，超时后强杀。
func (m *MagpieManager) Stop() error {
	m.mu.Lock()
	cmd := m.cmd
	m.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		// 不是控制台启动的：只能提示用户手动处理，或按 PID 发信号。
		return errors.New("magpie 不是由控制台启动的，请用系统方式停止（或关闭 magpie 窗口）")
	}
	logInfo("正在停止 magpie（pid %d）", cmd.Process.Pid)
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		if runtime.GOOS == "windows" {
			_ = cmd.Process.Kill()
		}
	}
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		logWarn("magpie 未在 8 秒内退出，强制结束")
		_ = cmd.Process.Kill()
	}
	m.notify()
	return nil
}

func (m *MagpieManager) Restart() error {
	if err := m.Stop(); err != nil {
		// 停止失败也继续尝试启动 —— 用户点「重启」的意图很明确。
		logWarn("停止时出错：%v", err)
	}
	time.Sleep(500 * time.Millisecond)
	return m.Start()
}

// waitReady 轮询到 magpie 可用为止，最多 timeout。
func (m *MagpieManager) waitReady(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := m.client.Ping(ctx)
		cancel()
		if err == nil {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}

// detachProcess 让子进程不随控制台一起退出（Unix 用新会话）。
func detachProcess(cmd *exec.Cmd) {
	setSysProcAttr(cmd)
}

// gatewayStartedAt 读 magpie 自己写在数据目录里的 gateway.json，取它的启动时间。
// 桌面版 magpie 会写这个文件（{"addr","pid","started","version","host"}），
// 在没有 /proc 的平台上（Windows、macOS）这是唯一能拿到运行时间的来源。
func gatewayStartedAt(dataDir string) time.Time {
	if dataDir == "" {
		return time.Time{}
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "gateway.json"))
	if err != nil {
		return time.Time{}
	}
	var g struct {
		Started string `json:"started"`
	}
	if json.Unmarshal(b, &g) != nil || g.Started == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, g.Started)
	if err != nil {
		return time.Time{}
	}
	return t
}

// expandPath 处理 ~ 与相对路径。
func expandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
