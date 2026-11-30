package main

import (
	"net/http"
	"net/url"
	"time"
)

// httpClientFor 按配置构建出站客户端（只影响鹊桥自己发出的请求）：
//   - HttpProxy 非空时走指定代理（支持 http/https/socks5）；
//   - 否则沿用系统环境变量里的代理（HTTP_PROXY / HTTPS_PROXY）。
//
// magpie 进程的代理是另一个配置项 MagpieProxy，通过环境变量注入子进程，
// 见 magpie_manager.go 的 magpieEnv —— 两者互不影响。
//
// timeout 为 0 表示不限总时长（下载大文件时用），只靠 TCP 超时兜底。
func httpClientFor(cfg Config, timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyFromEnvironment
	// 不限总时长时也要有阶段超时：坏掉的加速源常常是「连上了但永不回包」，
	// 没有这两条就会一直挂着，用户只能看到进度条不动。
	tr.TLSHandshakeTimeout = 15 * time.Second
	tr.ResponseHeaderTimeout = 30 * time.Second
	if p := cfg.HttpProxy; p != "" {
		if u, err := url.Parse(p); err == nil && u.Host != "" {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

// shortURLHost 只留 URL 的域名，用于把多地址的失败原因拼成一句人话。
func shortURLHost(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

// mirrorURL 把 GitHub 原始地址套上加速源前缀。
// 公共加速源（ghfast.top、gh-proxy.com 等）都是「前缀 + 原地址」的形式。
func mirrorURL(mirror, raw string) string {
	if mirror == "" {
		return raw
	}
	return mirror + raw
}
