package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// consoleVersion 由构建脚本用 -ldflags 注入；开发时显示 dev。
var consoleVersion = "dev"

func main() {
	var (
		addr    = flag.String("addr", "", "监听地址，默认 127.0.0.1:8100（或 MAGPIE_BRIDGE_ADDR）")
		dataDir = flag.String("data", "", "控制台数据目录（或 MAGPIE_BRIDGE_DATA）")
		baseURL = flag.String("base", "", "反向代理前缀，如 /app/magpiebridge")
		sock    = flag.String("sock", "", "额外监听的 unix socket 路径（或 MAGPIE_BRIDGE_SOCK）")
		noOpen  = flag.Bool("no-open", false, "不自动打开浏览器")
		showVer = flag.Bool("version", false, "打印版本后退出")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("magpie-bridge %s (%s/%s)\n", consoleVersion, runtime.GOOS, runtime.GOARCH)
		return
	}

	listenAddr := firstNonEmpty(*addr, os.Getenv("MAGPIE_BRIDGE_ADDR"), "127.0.0.1:8100")
	dir := firstNonEmpty(*dataDir, os.Getenv("MAGPIE_BRIDGE_DATA"), defaultDataDir())
	base := strings.TrimRight(firstNonEmpty(*baseURL, os.Getenv("MAGPIE_BRIDGE_BASE")), "/")
	sockPath := firstNonEmpty(*sock, os.Getenv("MAGPIE_BRIDGE_SOCK"))

	store, err := NewConfigStore(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化配置失败: %v\n", err)
		os.Exit(1)
	}

	logs.setStdout(os.Stdout)
	logs.setColor(isTerminal())
	logs.initFile(filepath.Join(dir, "console.log"))
	defer logs.flush()

	logInfo("鹊桥 Magpie 控制台 %s 启动中…", consoleVersion)
	logInfo("数据目录：%s", dir)

	srv := newServer(store)
	srv.baseURL = base

	// 后台跟踪 magpie 日志
	cfg := store.Get()
	stopTail := make(chan struct{})
	go tailMagpieLog(cfg.MagpieLogFile, stopTail)

	// 后台刷新更新信息
	go func() {
		refreshUpdateCache(store)
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				refreshUpdateCache(store)
			case <-stopTail:
				return
			}
		}
	}()

	handler := withMiddleware(base, srv.routes())
	httpSrv := &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		// 不设 WriteTimeout：SSE 长连接需要一直挂着。
		IdleTimeout: 120 * time.Second,
	}

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		logError("无法监听 %s：%v", listenAddr, err)
		os.Exit(1)
	}
	logInfo("已监听 http://%s%s", listenAddr, base)

	// 鹊桥是 magpie 唯一的可视化管控入口，两者生命周期绑定：鹊桥在，magpie 就在；
	// 鹊桥停，magpie 也停。所以启动时如果 magpie 没在跑，就自动把它拉起来——
	// 用户不需要去命令行或别处启停 magpie（那两条路只留给排障和高级用法）。
	go func() {
		// 先清残留：卸载时选了「删除全部数据」、旧版本又没停 magpie，就会留下
		// 一个「程序文件已删、进程还在占端口」的孤儿。不清掉的话，重装后界面
		// 显示一个重启不了的「运行中」，点启动还会撞端口。
		srv.mgr.reapOrphan()

		// 已经在跑（控制台自己重启的常见情形）：补一次密钥与界面形态。
		if srv.mgr.alreadyRunning() {
			if _, err := ensureGatewayKey(srv.store); err != nil {
				logWarn("写入 magpie 网关密钥失败：%v", err)
			}
			srv.applyUIMode()
			return
		}

		// 没在跑：自动启动。用户点了「停用」或没有可用版本时跳过——那是有意的
		// 状态，不该被启动流程推翻。
		cfg := srv.store.Get()
		if cfg.MagpieDisabled {
			logInfo("magpie 已被停用，不自动启动；可在「版本管理」里切换并启动一个版本")
			return
		}
		if cfg.MagpieBin == "" {
			logInfo("还没有可用的 magpie 版本，可在「版本管理」里下载")
			return
		}
		if err := srv.mgr.Start(); err != nil {
			logWarn("自动启动 magpie 失败：%v", err)
			return
		}
		if srv.mgr.waitReady(90 * time.Second) {
			if _, err := ensureGatewayKey(srv.store); err != nil {
				logWarn("写入 magpie 网关密钥失败：%v", err)
			}
			srv.applyUIMode()
		} else {
			logWarn("magpie 启动后 90 秒内仍不可用")
		}
	}()

	// 飞牛的网关不走 TCP，而是连应用目录下的 unix socket（manifest 旁边的
	// app/ui/config 里用 gatewaySocket 声明）。少了这个监听，页面会直接报 Bad Gateway。
	if sockPath != "" {
		if err := listenUnix(httpSrv, sockPath); err != nil {
			// socket 起不来不影响本机直接访问，但要留下明确原因，否则只会看到网关的 502。
			logError("无法监听 unix socket %s：%v", sockPath, err)
		} else {
			logInfo("已监听 unix socket：%s", sockPath)
			defer os.Remove(sockPath)
		}
	}

	url := "http://" + displayAddr(listenAddr) + base + "/"
	logInfo("控制台地址：%s", url)
	if !*noOpen && os.Getenv("MAGPIE_BRIDGE_NO_OPEN") == "" {
		go func() {
			time.Sleep(600 * time.Millisecond)
			openBrowser(url)
		}()
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		logError("HTTP 服务异常退出：%v", err)
	case s := <-sig:
		logInfo("收到 %s，正在关闭…", s)
	}
	close(stopTail)

	// 鹊桥和 magpie 的生命周期绑定：控制台退出就带走 magpie。
	// 限时 4 秒——FPK 的 stop 脚本等 5 秒就会 SIGKILL 控制台，超时没停完的部分
	// 由脚本里的 stop-magpie 兜底。
	stopped := make(chan struct{})
	go func() {
		if err := srv.mgr.Stop(); err != nil {
			logInfo("退出时停止 magpie：%v", err)
		}
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(4 * time.Second):
		logWarn("退出时停止 magpie 超时，交给 FPK 的 stop 脚本收尾")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	httpSrv.Shutdown(ctx)
	logs.flush()
}

// listenUnix 在 path 上起一个 unix socket，用同一份 handler 提供服务。
// 飞牛网关通过它访问应用；权限给到 0660，只允许同用户/同组连接。
func listenUnix(srv *http.Server, path string) error {
	// 上次异常退出可能留下死 socket，先清掉，否则 Listen 会报 address already in use。
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	if d := filepath.Dir(path); d != "" && d != "." {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o660); err != nil {
		logWarn("无法设置 socket 权限 %s：%v", path, err)
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logError("unix socket 服务异常退出：%v", err)
		}
	}()
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// defaultDataDir 选控制台自己的数据目录：
//   - 飞牛 FPK：/var/apps/magpiebridge/var（TRIM_PKGVAR）
//   - 其它：~/.config/magpie-bridge
func defaultDataDir() string {
	if v := os.Getenv("TRIM_PKGVAR"); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".config", "magpie-bridge")
	}
	return "./data"
}

// displayAddr 把 0.0.0.0 / :: 换成 localhost，方便直接点开。
func displayAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// withMiddleware 加通用响应头与访问日志。
func withMiddleware(base string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 飞牛网关反代到 /app/magpiebridge 时，请求路径带前缀。这里先剥掉，
		// 让后端路由表与直接访问 http://127.0.0.1:8100 时保持一致——
		// 否则 iframe 里的页面能打开，但所有 /api/* 都会 404。
		if base != "" {
			if r.URL.Path == base {
				r.URL.Path = "/"
			} else if strings.HasPrefix(r.URL.Path, base+"/") {
				r.URL.Path = strings.TrimPrefix(r.URL.Path, base)
			}
		}
		start := time.Now()
		// 安全响应头。控制台可能被嵌进飞牛网关的 iframe，因此不能设 X-Frame-Options: DENY。
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		// 静态资源不记日志，否则一次首屏就刷十几行。
		// SSE 长连接也不记「结束耗时」——那是连接存活时长，没有参考价值。
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasSuffix(r.URL.Path, "/stream") {
			logInfo("%s %s → %d (%s)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Flush 让 statusRecorder 仍然满足 http.Flusher（SSE 必需）。
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func isTerminal() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
