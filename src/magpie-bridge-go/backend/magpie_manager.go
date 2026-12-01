package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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
	Managed   bool       `json:"managed"`  // 是否由控制台启动
	Disabled  bool       `json:"disabled"` // 用户点了「停用」：不使用任何版本
	PID       int        `json:"pid"`
	Version   string     `json:"version"`
	Serves    string     `json:"serves"`
	Window    bool       `json:"window"`
	Models    int        `json:"models"`
	MCPHub    bool       `json:"mcpHub"`
	Port      int        `json:"port"`   // magpie 网关端口
	WebURL    string     `json:"webUrl"` // magpie 自己的网页界面（控制台内嵌的子路径）
	StartedAt *time.Time `json:"startedAt"`
	UptimeSec int64      `json:"uptimeSec"`
	Error     string     `json:"error,omitempty"`
	// AuthError 非空表示「magpie 在运行，但控制台的请求被它拒了」
	// （没带密钥 401，或者被限流 429）。这时 Running 仍然是 true ——
	// 进程确实活着，只是控制台读不到它的状态。
	AuthError string `json:"authError,omitempty"`
	// 控制台自身
	ConsolePID       int     `json:"consolePid"`
	ConsoleUptimeSec int64   `json:"consoleUptimeSec"`
	ConsoleVersion   string  `json:"consoleVersion"`
	CPUPercent       float64 `json:"cpuPercent"`
	MemUsedMB        float64 `json:"memUsedMB"`
	MemTotalMB       float64 `json:"memTotalMb"`
	Hostname         string  `json:"hostname"`
}

type MagpieManager struct {
	store  *ConfigStore
	client *MagpieClient
	mu     sync.Mutex
	cmd    *exec.Cmd
	// 由控制台启动时记下启动时间，用于算运行时长
	startedAt    time.Time
	consoleStart time.Time
	lastErr      string
	subs         map[chan struct{}]struct{}
	subsMu       sync.Mutex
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
	cmd := m.cmd
	m.mu.Unlock()
	managed := cmd != nil && cmd.Process != nil
	st := MagpieStatus{
		Port:             cfg.magpiePort(),
		Managed:          managed,
		Disabled:         cfg.MagpieDisabled,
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
		// 控制台升级重启后，之前它拉起的 magpie 已经不在 m.cmd 里了。
		// 这时按「可执行文件在不在鹊桥的版本目录下」判断归属，避免把一个
		// 本来归自己管的进程显示成「由系统启动」，连停止按钮都不给。
		if !st.Managed {
			st.Managed = m.ownsBinary(info.PID)
		}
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

	// HTTP 不通：先分清「连不上」和「连上了但被拒」。
	//
	// 401/403/429 说明 magpie 明明在跑，只是控制台的请求被它挡了
	// （NAS 上常见：magpie 跑在网桥后面，控制台被当成远端，没密钥就 401，
	// 反复重试累计 50 次后被 429 限流）。这时如果把 Running 判成 false，
	// 概览页就会显示「未运行」，还会给一个根本点不动的「启动」按钮。
	var httpErr *magpieHTTPError
	if errors.As(err, &httpErr) && isAuthStatus(httpErr.Status) {
		st.Running = true
		st.AuthError = authStatusText(httpErr)
		// 进程信息拿不到完整版，就用 magpie 自己写的 gateway.json 兜底。
		if pid, version, started := gatewayFileInfo(cfg.MagpieDataDir); pid > 0 {
			st.PID = pid
			if st.Version == "" {
				st.Version = version
			}
			if !st.Managed {
				st.Managed = m.ownsBinary(pid)
			}
			if !started.IsZero() {
				up := time.Since(started)
				st.StartedAt = &started
				st.UptimeSec = int64(up.Seconds())
			}
			st.CPUPercent = sysCPU.sample()
			st.MemUsedMB = procRSSMB(pid)
			_, st.MemTotalMB = readMemInfo()
		}
		m.mu.Lock()
		m.lastErr = st.AuthError
		m.mu.Unlock()
		return st
	}

	st.Error = "无法连接 magpie 网关：" + err.Error()
	m.mu.Lock()
	m.lastErr = st.Error
	m.mu.Unlock()
	return st
}

// ownsBinary 判断这个 PID 跑的可执行文件是不是控制台自己下载的版本。
//
// 只看路径：控制台把每个版本放在 <数据目录>/magpie/versions/<版本>/magpie，
// 落在这个目录下的进程一定是控制台（哪怕是升级前的旧控制台）拉起的，
// 也就该归控制台管。升级后 m.cmd 是空的，没有这条判断就只能提示
// 「magpie 不是由控制台启动的」，用户明明是从鹊桥里装的版本却停不掉。
func (m *MagpieManager) ownsBinary(pid int) bool {
	if pid <= 0 {
		return false
	}
	exe := procExePath(pid)
	if exe == "" {
		return false
	}
	exe = filepath.Clean(exe)
	root := filepath.Join(m.store.Dir(), "magpie", "versions")
	// 两个候选都要比：控制台是用 $VARDIR 原值拼路径启动 magpie 的，所以
	// /proc/<pid>/exe 里通常也是未解析的形式；但数据目录在飞牛上是个符号链接
	// （/var/apps/<app>/var -> /vol1/@appdata/<app>），手工启动或换过目录时
	// 拿到的可能是真实路径。只比一种会漏。
	for _, r := range []string{root, realPath(root)} {
		if r == "" {
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(r), exe)
		if err != nil {
			continue
		}
		if rel != "." && !strings.HasPrefix(rel, "..") {
			return true
		}
	}
	return false
}

// realPath 解析符号链接，失败时返回原值（空串返回空串）。
func realPath(p string) string {
	if p == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// isAuthStatus 判断这个状态码是不是「magpie 在跑、但不让控制台读」。
func isAuthStatus(code int) bool {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		return true
	}
	return false
}

// authStatusText 把鉴权失败翻译成一句人话，附上 magpie 的原始说明。
func authStatusText(e *magpieHTTPError) string {
	var why string
	switch e.Status {
	case http.StatusTooManyRequests:
		why = "magpie 正在限流：连续失败鉴权太多。控制台会读 magpie 自己的网关密钥来认证，稍等片刻会自动恢复"
	case http.StatusUnauthorized, http.StatusForbidden:
		why = "magpie 拒绝了控制台的请求：需要一把可用的网关密钥。magpie 跑在容器里时，宿主机看不到它的数据目录，请在 magpie 网页「Gateway › Gateway keys」生成一把密钥，填到「设置 › magpie 网关密钥」；如果 magpie 直接跑在宿主机上，也可以把「设置 › magpie 数据目录」指到它真正在用的目录（里面的 settings.json 有 lanKey）"
	default:
		why = "magpie 拒绝了控制台的请求"
	}
	if e.Msg != "" {
		return why + "（magpie：" + e.Msg + "）"
	}
	return why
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
	// 端口上已经有一个 magpie 在跑时不能盲起：再起一个只会 bind 失败。先确认
	// 它归不归鹊桥管——归鹊桥管说明已经在运行，别人的则要提示用户先处理掉。
	if m.alreadyRunning() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		st := m.Status(ctx)
		cancel()
		if st.PID > 0 && m.ownsBinary(st.PID) {
			return errors.New("magpie 已经在运行")
		}
		return fmt.Errorf("%w（%s），端口 %d 被它占着；请先用它自己的方式停止，或换一个端口", errNotManaged, procExePath(st.PID), st.Port)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cmd != nil && m.cmd.Process != nil {
		if err := m.cmd.Process.Signal(os.Signal(nil)); err == nil {
			return errors.New("magpie 已经在运行")
		}
	}

	cfg := m.store.Get()
	bin := cfg.MagpieBin
	if cfg.MagpieDisabled {
		return errors.New("magpie 已被停用：请先在「版本管理」里切换并启动一个版本")
	}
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

	// 先把网关密钥写进 magpie 的 caller-keys.json，再拉起进程：这样 magpie
	// 一起来就认这把密钥，控制台读状态不需要用户手工生成、复制、粘贴
	// （见 magpie_key.go）。写不进去（容器部署时宿主机看不到数据目录）
	// 只记一条警告，不影响启动本身。
	if _, err := ensureGatewayKey(m.store); err != nil {
		logWarn("写入 magpie 网关密钥失败：%v", err)
	}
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
	// 新进程可能听在别的端口上（或者用户改了网页端口），重新发现一次。
	forgetWebEndpoint()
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

// errNotManaged 表示「这个 magpie 不是鹊桥启动的」——鹊桥不该去停它，也不该
// 在它占着端口的情况下再起一个。
var errNotManaged = errors.New("magpie 不是由鹊桥启动的")

// Stop 停止 magpie。优先优雅信号，超时后强杀。
//
// 只停「归鹊桥管」的那个：有子进程句柄（本次拉起的），或者进程的可执行文件
// 落在鹊桥的版本目录下（控制台重启过、或升级前由旧控制台拉起）。用户自己
// 在别处启动的 magpie 不动——那不是鹊桥的资产，停了等于越权。
func (m *MagpieManager) Stop() error {
	m.mu.Lock()
	cmd := m.cmd
	m.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		pid := cmd.Process.Pid
		logInfo("正在停止 magpie（pid %d）", pid)
		if err := interruptProcess(pid); err != nil {
			_ = killProcess(pid)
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
		forgetWebEndpoint()
		return nil
	}

	// 没有子进程句柄：问一下 magpie 自己在跑哪个 PID，再确认归属。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	st := m.Status(ctx)
	cancel()
	if !st.Running || st.PID <= 0 {
		return errors.New("magpie 没有在运行")
	}
	if !m.ownsBinary(st.PID) {
		return fmt.Errorf("%w（%s）", errNotManaged, procExePath(st.PID))
	}
	pid := st.PID
	logInfo("正在停止 magpie（pid %d，由鹊桥安装的版本）", pid)
	if err := interruptProcess(pid); err != nil {
		logWarn("发送停止信号失败：%v，改为强制结束", err)
		_ = killProcess(pid)
	}
	// 等它真的退出：magpie 收到 SIGINT 要收尾（写 gateway.json、关监听）。
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			m.notify()
			forgetWebEndpoint()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	logWarn("magpie 未在 8 秒内退出，强制结束")
	if err := killProcess(pid); err != nil {
		return fmt.Errorf("结束 magpie 失败：%w", err)
	}
	m.notify()
	forgetWebEndpoint()
	return nil
}

// alreadyRunning 快速判断 magpie 是否已经在跑（不等待）。
//
// 与 waitReady 的区别：waitReady 会一直轮询到就绪为止，没在跑时要等满超时；
// 启动流程里「在跑就接管、没跑就自己拉起」需要的是立刻知道结果，所以单独一个
// 短超时的探测。
func (m *MagpieManager) alreadyRunning() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return m.client.Ping(ctx) == nil
}

// processAlive 判断 PID 是否还活着。
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return procAlive(pid)
}

// binaryGone 判断这个 PID 跑的可执行文件是不是已经被删掉了。
//
// 场景：用户卸载时选了「删除全部数据」，但旧版本只停控制台、不停 magpie，
// 数据目录被 rm -rf 之后进程还在跑——它的程序文件已经不存在了。重装后新控制台
// 探测到它、按路径认领（ownsBinary 会剥掉 "(deleted)" 后缀），界面显示「运行中」，
// 但点重启必然失败，因为文件根本没了。
func (m *MagpieManager) binaryGone(pid int) bool {
	if !m.ownsBinary(pid) {
		return false
	}
	if procExeDeleted(pid) {
		return true
	}
	exe := procExePath(pid)
	if exe == "" {
		return false
	}
	_, err := os.Stat(exe)
	return errors.Is(err, os.ErrNotExist)
}

// orphanCandidates 从进程表里挑出「程序文件已被删除、且原本跑的是鹊桥版本目录下的
// 二进制」的进程。抽成纯函数是为了能直接单测：Windows 上没法删掉正在运行的 exe，
// 这个场景只有在 Linux 上才会真实出现。
func orphanCandidates(procs []procInfo, root string, self int) []procInfo {
	root = filepath.Clean(root)
	out := make([]procInfo, 0, 1)
	for _, p := range procs {
		if p.PID == self || p.PID <= 0 || !p.Deleted {
			continue
		}
		rel, err := filepath.Rel(root, filepath.Clean(p.Exe))
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		out = append(out, p)
	}
	return out
}

// reapOrphan 收掉「程序文件已经被删掉」的残留 magpie，返回是否收掉了一个。
//
// 只处理归鹊桥管（可执行文件在版本目录下）且文件已消失的进程：这是卸载没停干净
// 留下的孤儿，留着只会占端口、让界面显示一个重启不了的「运行中」。用户自己装或
// 系统服务管理的 magpie 不在版本目录下，这里一律不碰。
func (m *MagpieManager) reapOrphan() bool {
	reaped := false

	// 第一条路：magpie 还在正常应答，只是程序文件没了。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	st := m.Status(ctx)
	cancel()
	if st.Running && st.PID > 0 && m.binaryGone(st.PID) {
		logWarn("发现残留的 magpie（pid %d）：它的程序文件已被删除（多半是卸载时没停干净），正在结束它", st.PID)
		if err := m.Stop(); err != nil {
			logWarn("结束残留 magpie 失败：%v", err)
		} else {
			reaped = true
		}
	}

	// 第二条路：magpie 已经不应答（端口被别人占了、或它自己卡住），只能扫进程表。
	// 只在 /proc 可用的平台上有效，Windows 开发机返回空表。
	root := filepath.Join(m.store.Dir(), "magpie", "versions")
	for _, p := range orphanCandidates(listProcesses(), root, os.Getpid()) {
		logWarn("发现残留的 magpie（pid %d）：程序文件 %s 已被删除，正在结束它", p.PID, p.Exe)
		if err := interruptProcess(p.PID); err != nil {
			_ = killProcess(p.PID)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && processAlive(p.PID) {
			time.Sleep(100 * time.Millisecond)
		}
		if processAlive(p.PID) {
			_ = killProcess(p.PID)
		}
		reaped = true
	}
	return reaped
}

func (m *MagpieManager) Restart() error {
	if err := m.Stop(); err != nil {
		// 归鹊桥管的进程停不下来：继续尝试启动意义不大（端口还被占着），
		// 直接把原因交给调用方。别的错误（本来就没在跑）仍然继续。
		if errors.Is(err, errNotManaged) {
			return err
		}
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

// gatewayFileInfo 读 magpie 自己写的 gateway.json，拿到 pid / 版本 / 启动时间。
// 用在「magpie 在跑但控制台读不到状态」的场合（401 / 429），
// 这样概览页至少还能显示进程号、版本和运行时长。
func gatewayFileInfo(dataDir string) (pid int, version string, started time.Time) {
	if dataDir == "" {
		return 0, "", time.Time{}
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "gateway.json"))
	if err != nil {
		return 0, "", time.Time{}
	}
	var g struct {
		PID     int    `json:"pid"`
		Version string `json:"version"`
		Started string `json:"started"`
	}
	if json.Unmarshal(b, &g) != nil {
		return 0, "", time.Time{}
	}
	if g.Started != "" {
		if t, err := time.Parse(time.RFC3339, g.Started); err == nil {
			started = t
		}
	}
	return g.PID, g.Version, started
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
