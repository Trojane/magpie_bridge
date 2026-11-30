package main

import (
	"net/http"
	"net/url"
	"time"
)

// httpClientFor 按配置构建出站客户端：
//   - HttpProxy 非空时走指定代理（支持 http/https/socks5）；
//   - 否则沿用系统环境变量里的代理（HTTP_PROXY / HTTPS_PROXY）。
//
// timeout 为 0 表示不限总时长（下载大文件时用），只靠 TCP 超时兜底。
func httpClientFor(cfg Config, timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyFromEnvironment
	if p := cfg.HttpProxy; p != "" {
		if u, err := url.Parse(p); err == nil && u.Host != "" {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

// mirrorURL 把 GitHub 原始地址套上加速源前缀。
// 公共加速源（ghfast.top、gh-proxy.com 等）都是「前缀 + 原地址」的形式。
func mirrorURL(mirror, raw string) string {
	if mirror == "" {
		return raw
	}
	return mirror + raw
}
