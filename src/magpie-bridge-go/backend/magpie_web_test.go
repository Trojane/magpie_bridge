package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestPortOfAddr(t *testing.T) {
	cases := map[string]int{
		"127.0.0.1:3430": 3430,
		"[::1]:3431":     3431,
		":3432":          3432,
		"3433":           3433,
		"":               0,
		"nonsense":       0,
	}
	for addr, want := range cases {
		if got := portOfAddr(addr); got != want {
			t.Errorf("portOfAddr(%q) = %d，想要 %d", addr, got, want)
		}
	}
}

func TestParseUnitWeb(t *testing.T) {
	unit := `[Service]
ExecStart=/home/troja/.local/bin/magpie serve --web=127.0.0.1:3430
Environment="MAGPIE_WEB_KEY=test-web-key"
`
	ep := parseUnitWeb(unit)
	if ep.Port != 3430 || ep.Key != "test-web-key" {
		t.Fatalf("parseUnitWeb = %+v，想要 {3430 test-web-key}", ep)
	}

	if ep := parseUnitWeb("[Service]\nExecStart=/usr/bin/magpie serve\n"); ep.ok() {
		t.Errorf("没有 --web= 时不该给出端口，得到 %+v", ep)
	}
}

func TestWebPageEndpoint(t *testing.T) {	dir := t.TempDir()

	// 没有 web-page.json：表示「浏览器访问」没开。
	if ep := webPageEndpoint(dir); ep.ok() {
		t.Errorf("没有文件时应当没有网页端口，得到 %+v", ep)
	}

	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "web-page.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// mode 为空同样是关的。
	write(`{"mode":"","port":3430,"key":"k1"}`)
	if ep := webPageEndpoint(dir); ep.ok() {
		t.Errorf("mode 为空时应当没有网页端口，得到 %+v", ep)
	}

	// port 为 0 时按 magpie 的默认 3430 处理。
	write(`{"mode":"local","port":0,"key":"k2"}`)
	if ep := webPageEndpoint(dir); ep.Port != defaultMagpieWebPort || ep.Key != "k2" {
		t.Errorf("port=0 时应回落 3430，得到 %+v", ep)
	}

	write(`{"mode":"lan","port":3500,"key":"k3"}`)
	if ep := webPageEndpoint(dir); ep.Port != 3500 || ep.Key != "k3" {
		t.Fatalf("webPageEndpoint = %+v，想要 {3500 k3}", ep)
	}
}

// TestWebPageAnswers 用一个进程内的 HTTP 服务冒充 magpie 页面：
// 只有回应里带 magpie 字样的端口才算数，别的程序占着端口不能被误认。
func TestWebPageAnswers(t *testing.T) {
	magpiePage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>magpie web</title></head><body>hi</body></html>`)
	}))
	defer magpiePage.Close()
	if !webPageAnswers(portOfURL(t, magpiePage.URL)) {
		t.Fatal("页面里有 magpie 字样时应当认作 magpie 网页")
	}

	otherPage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<!doctype html><title>something else</title>`)
	}))
	defer otherPage.Close()
	if webPageAnswers(portOfURL(t, otherPage.URL)) {
		t.Fatal("不带 magpie 字样的页面不该被认作 magpie 网页")
	}

	// 没人监听的端口：拿一个刚关掉的端口来试。
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedPort := portOfURL(t, closed.URL)
	closed.Close()
	if webPageAnswers(closedPort) {
		t.Fatal("没有监听时应当返回 false")
	}
}

// portOfURL 从 httptest 给的 http://host:port 里取端口。
// 不能用 portOfAddr：它只认 --web= 那种裸地址，不处理 scheme。
func portOfURL(t *testing.T, raw string) int {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("解析 %q 失败：%v", raw, err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("%q 里没有端口：%v", raw, err)
	}
	return port
}
