package main

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
)

// 控制台没有自己的登录口令：飞牛应用通过统一网关注入身份，控制台只绑定本机端口，
// 因此这里不再有会话、限速与密码。保留的只是请求/响应的小工具。

// clientIP 取真实客户端地址。控制台可能被飞牛网关反代，
// 这时 RemoteAddr 是网关本机地址，需要看 X-Forwarded-For 的第一个。
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.IndexByte(xff, ','); i > 0 {
			xff = xff[:i]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	if rip := r.Header.Get("X-Real-IP"); rip != "" {
		return strings.TrimSpace(rip)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---------- 基础响应 ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = jsonEncode(w, v)
}

func jsonEncode(w http.ResponseWriter, v any) error {
	enc := json.NewEncoder(w)
	// 前端不做 HTML 转义，让中文与 URL 原样通过。
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
