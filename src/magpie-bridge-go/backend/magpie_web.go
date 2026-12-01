package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 这里回答一个问题：控制台反代 /magpie/ 时，到底该连哪个端口？
//
// 以前固定用「网关端口 + 1」，因为控制台自己拉起 magpie 时用 `magpie web
// --addr 127.0.0.1:<网关端口+1>` 指定了网页端口。但 magpie 并不总是由控制台
// 拉起，也不总是听那个端口：
//
//   - app（托盘/桌面版）的「设置 › 网络与共享 › 浏览器访问」打开后，网页端口
//     由 <数据目录>/web-page.json 的 mode+port 决定，不看 --addr；
//   - 装了系统服务（magpie serve --web=…）时，网页端口写在服务单元文件里，
//     而 `magpie web` 会「让路」—— 发现有人已经在服务这个页面就直接退出，
//     于是控制台指定的端口上什么都没有；
//   - magpie 自己的默认网页端口是 3430，不是「网关端口 + 1」。
//
// 端口对不上时，页面资源可能已经从缓存里加载过，但每个 /api/ 请求都会打到
// 控制台→控制台连错端口→502，用户看到的就是「很多接口都无法使用」。
//
// 所以这里做一次发现：按优先级找出真正在提供 magpie 页面的端口，并带上那个
// 页面自己的密钥（cookie 名就是 magpie_web_<网页端口>）。找不到就返回空，
// 由调用方给出一句能照着做的提示，而不是一串 dial 错误。

// defaultMagpieWebPort 是 magpie 自己的默认网页端口：`magpie web` 的 --addr
// 缺省值，也是 web-page.json 里 port 为 0 时的取值。
const defaultMagpieWebPort = 3430

// webEndpoint 是 magpie 网页界面的真实位置。
type webEndpoint struct {
	Port int
	Key  string
}

func (e webEndpoint) ok() bool { return e.Port > 0 }

// webEndpointCache 缓存发现结果：一次页面加载会并发几十个 /api/ 请求，
// 不能每个请求都去探测一遍端口。
type webEndpointCache struct {
	mu  sync.Mutex
	sig string
	ep  webEndpoint
	at  time.Time
}

var webCache webEndpointCache

const (
	webCacheTTL      = 10 * time.Second
	webCacheFailTTL  = 3 * time.Second
	webDialTimeout   = 250 * time.Millisecond
	webProbeTimeout  = 800 * time.Millisecond
	webPageProbeSize = 4096
)

// webEndpoint 返回反代 magpie 网页时应该连的端口与密钥。
func (c Config) webEndpoint() webEndpoint {
	sig := c.magpieAddr() + "|" + c.MagpieDataDir + "|" + strconv.Itoa(c.MagpieWebPort)
	now := time.Now()

	webCache.mu.Lock()
	if webCache.sig == sig {
		ttl := webCacheTTL
		if !webCache.ep.ok() {
			ttl = webCacheFailTTL
		}
		if now.Sub(webCache.at) < ttl {
			ep := webCache.ep
			webCache.mu.Unlock()
			return ep
		}
	}
	webCache.mu.Unlock()

	ep := discoverWebEndpoint(c)

	webCache.mu.Lock()
	webCache.sig, webCache.ep, webCache.at = sig, ep, now
	webCache.mu.Unlock()
	return ep
}

// forgetWebEndpoint 清掉缓存：启动/停止 magpie、改设置之后都要调，
// 否则会拿旧端口继续反代。
func forgetWebEndpoint() {
	webCache.mu.Lock()
	webCache.sig, webCache.ep, webCache.at = "", webEndpoint{}, time.Time{}
	webCache.mu.Unlock()
}

// discoverWebEndpoint 按优先级探测网页端口。
func discoverWebEndpoint(c Config) webEndpoint {
	// 0) 用户在设置里手动指定了端口：只信它。
	if c.MagpieWebPort > 0 && c.MagpieWebPort <= 65535 {
		if webPageAnswers(c.MagpieWebPort) {
			return webEndpoint{Port: c.MagpieWebPort, Key: c.MagpieKey}
		}
		return webEndpoint{}
	}

	// 1) 控制台自己拉起的 magpie：--addr 永远是「网关端口 + 1」。
	if own := c.magpieWebPort(); webPageAnswers(own) {
		return webEndpoint{Port: own, Key: c.MagpieKey}
	}

	// 2) app 形态的「浏览器访问」：web-page.json 里的 mode/port/key。
	if ep := webPageEndpoint(c.MagpieDataDir); ep.ok() && webPageAnswers(ep.Port) {
		return ep
	}

	// 3) 系统服务形态：服务单元文件里的 --web= 与 MAGPIE_WEB_KEY。
	if ep := daemonWebEndpoint(); ep.ok() && webPageAnswers(ep.Port) {
		return ep
	}

	// 4) 兜底：magpie 的默认网页端口。
	if webPageAnswers(defaultMagpieWebPort) {
		return webEndpoint{Port: defaultMagpieWebPort, Key: c.MagpieKey}
	}

	return webEndpoint{}
}

// webPageEndpoint 读 magpie app 写的 web-page.json。
// mode 为空表示「浏览器访问」是关的，此时没有网页端口。
func webPageEndpoint(dataDir string) webEndpoint {
	if dataDir == "" {
		return webEndpoint{}
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "web-page.json"))
	if err != nil {
		return webEndpoint{}
	}
	var conf struct {
		Mode string `json:"mode"`
		Port int    `json:"port"`
		Key  string `json:"key"`
	}
	if json.Unmarshal(b, &conf) != nil || conf.Mode == "" {
		return webEndpoint{}
	}
	port := conf.Port
	if port <= 0 || port > 65535 {
		port = defaultMagpieWebPort
	}
	return webEndpoint{Port: port, Key: conf.Key}
}

// daemonWebEndpoint 读 magpie 系统服务单元里的 --web= 与 MAGPIE_WEB_KEY。
func daemonWebEndpoint() webEndpoint {
	paths := make([]string, 0, 3)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, ".config", "systemd", "user", "magpie.service"))
	}
	paths = append(paths,
		"/etc/systemd/system/magpie.service",
		"/lib/systemd/system/magpie.service",
	)
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if ep := parseUnitWeb(string(b)); ep.ok() {
			return ep
		}
	}
	return webEndpoint{}
}

// parseUnitWeb 从 systemd 单元内容里抽 --web= 的端口与 MAGPIE_WEB_KEY。
func parseUnitWeb(unit string) webEndpoint {
	addr := ""
	for _, f := range strings.Fields(unit) {
		if v, ok := strings.CutPrefix(f, "--web="); ok {
			addr = strings.Trim(v, `"'`)
			break
		}
	}
	if addr == "" {
		return webEndpoint{}
	}
	port := portOfAddr(addr)
	if port <= 0 {
		return webEndpoint{}
	}
	key := ""
	for _, line := range strings.Split(unit, "\n") {
		line = strings.TrimSpace(line)
		for _, prefix := range []string{`Environment="MAGPIE_WEB_KEY=`, `Environment=MAGPIE_WEB_KEY=`} {
			if v, ok := strings.CutPrefix(line, prefix); ok {
				key = strings.Trim(v, `"`)
				break
			}
		}
		if key != "" {
			break
		}
	}
	return webEndpoint{Port: port, Key: key}
}

// portOfAddr 从 "127.0.0.1:3430"、":3430" 或 "3430" 里取端口。
func portOfAddr(addr string) int {
	addr = strings.TrimSpace(addr)
	if _, p, err := net.SplitHostPort(addr); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			return n
		}
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(addr, ":")); err == nil {
		return n
	}
	return 0
}

// webPageAnswers 判断这个端口上是不是真的住着 magpie 的网页。
//
// 只看 TCP 能不能连上不够：端口可能被别的程序占着，把它的响应当成 magpie
// 页面反代出去只会更迷惑。所以连上之后还要取首页前 4KB，看里面有没有
// magpie 字样（未登录时的密钥页和登录后的页面都带）。
func webPageAnswers(port int) bool {
	if port <= 0 || port > 65535 {
		return false
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	conn, err := net.DialTimeout("tcp", addr, webDialTimeout)
	if err != nil {
		return false
	}
	conn.Close()

	client := &http.Client{Timeout: webProbeTimeout}
	resp, err := client.Get("http://" + addr + "/")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	buf := make([]byte, webPageProbeSize)
	n, _ := io.ReadFull(resp.Body, buf)
	return strings.Contains(strings.ToLower(string(buf[:n])), "magpie")
}

// magpieWebCookieName 是 magpie 网页登录态的 cookie 名：magpie_web_<网页端口>。
func magpieWebCookieName(port int) string {
	return "magpie_web_" + strconv.Itoa(port)
}
