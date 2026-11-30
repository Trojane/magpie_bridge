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
		addr    = flag.String("addr", "", "监听地址，默认 0.0.0.0:8100（或 MAGPIE_CONSOLE_ADDR）")
		dataDir = flag.String("data", "", "控制台数据目录（或 MAGPIE_CONSOLE_DATA）")
		baseURL = flag.String("base", "", "反向代理前缀，如 /app/magpieconsole")
		noOpen  = flag.Bool("no-open", false, "不自动打开浏览器")
		showVer = flag.Bool("version", false, "打印版本后退出")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("magpie-console %s (%s/%s)\n", consoleVersion, runtime.GOOS, runtime.GOARCH)
		return
	}

	listenAddr := firstNonEmpty(*addr, os.Getenv("MAGPIE_CONSOLE_ADDR"), "0.0.0.0:8100")
	dir := firstNonEmpty(*dataDir, os.Getenv("MAGPIE_CONSOLE_DATA"), defaultDataDir())
	base := strings.TrimRight(firstNonEmpty(*baseURL, os.Getenv("MAGPIE_CONSOLE_BASE")), "/")

	store, err := NewConfigStore(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化配置失败: %v\n", err)
		os.Exit(1)
	}

	logs.setStdout(os.Stdout)
	logs.setColor(isTerminal())
	logs.initFile(filepath.Join(dir, "console.log"))
	defer logs.flush()

	logInfo("鹊桥塔 Magpie 控制台 %s 启动中…", consoleVersion)
	logInfo("数据目录：%s", dir)

	srv := newServer(store)
	srv.baseURL = base

	// 后台跟踪 magpie 日志
	cfg := store.Get()
	stopTail := make(chan struct{})
	go tailMagpieLog(cfg.MagpieLogFile, stopTail)

	// 后台刷新更新信息
	go func() {
		refreshUpdateCache()
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				refreshUpdateCache()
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

	url := "http://" + displayAddr(listenAddr) + base + "/"
	logInfo("控制台地址：%s", url)
	if !*noOpen && os.Getenv("MAGPIE_CONSOLE_NO_OPEN") == "" {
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

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	httpSrv.Shutdown(ctx)
	logs.flush()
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
//   - 飞牛 FPK：/var/apps/magpieconsole/var（TRIM_PKGVAR）
//   - 其它：~/.config/magpie-console
func defaultDataDir() string {
	if v := os.Getenv("TRIM_PKGVAR"); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".config", "magpie-console")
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
		// 飞牛网关反代到 /app/magpieconsole 时，请求路径带前缀。这里先剥掉，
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
