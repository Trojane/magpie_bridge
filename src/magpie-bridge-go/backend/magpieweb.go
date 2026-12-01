package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
)

// magpieWebPath 是 magpie 自己那套网页界面在控制台下的挂载点。
//
// 为什么要在控制台里反代 magpie 的网页：飞牛只给每个应用一个对外入口
// （一个 socket、一个 /app/<appname> 前缀）。magpie 的网页本身不支持子路径
// 部署（它的二进制里没有任何 X-Forwarded-Prefix / MAGPIE_BASE 之类的支持），
// 所以只能由控制台代它处理前缀 —— 见 rewriteMagpieBody。
const magpieWebPath = "/magpie"

// magpieWebCookie 是 magpie 网页登录态的 cookie 名：magpie_web_<网页端口>。
//
// magpie 用「页面自己监听的端口」命名 cookie，所以端口必须取实际发现的那个，
// 不能想当然用「网关端口 + 1」—— 详见 magpie_web.go。
func magpieWebCookie(cfg Config, port int) string {
	if port <= 0 {
		port = cfg.magpieWebPort()
	}
	return magpieWebCookieName(port)
}

// webEndpointKey 让 Handler 把本次请求解析出的上游位置带进 Director。
type webEndpointKey struct{}

// magpieWebHandler 把 <base>/magpie/* 反代到 magpie 自己的网页服务。
func (s *server) magpieWebHandler() http.Handler {
	prefix := s.baseURL + magpieWebPath
	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			ep, _ := req.Context().Value(webEndpointKey{}).(webEndpoint)
			if !ep.ok() {
				return
			}
			target := "http://" + "127.0.0.1:" + strconv.Itoa(ep.Port)
			req.URL.Scheme = "http"
			req.URL.Host = strings.TrimPrefix(target, "http://")
			req.Host = req.URL.Host
			// 剥掉挂载点：magpie 自己不知道被挂在了子路径下。
			req.URL.Path = strings.TrimPrefix(req.URL.Path, magpieWebPath)
			if req.URL.Path == "" {
				req.URL.Path = "/"
			}
			req.Header.Del("Accept-Encoding")
			req.Header.Del("Authorization")
			// magpie 的网页鉴权走 cookie；控制台持有密钥，替用户带上，
			// 这样从飞牛点进来不用再手输一次。cookie 名跟着实际端口走。
			if ep.Key != "" {
				req.Header.Set("Cookie", magpieWebCookieName(ep.Port)+"="+ep.Key)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			return rewriteMagpieResponse(resp, prefix)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			// 连接失败多半是 magpie 换了端口/刚重启，清掉缓存下次重新发现。
			forgetWebEndpoint()
			ep, _ := r.Context().Value(webEndpointKey{}).(webEndpoint)
			writeMagpieWebProblem(w, r, ep, "无法连接 magpie 的网页界面："+err.Error())
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ep := s.store.Get().webEndpoint()
		if !ep.ok() {
			writeMagpieWebProblem(w, r, ep, "")
			return
		}
		ctx := context.WithValue(r.Context(), webEndpointKey{}, ep)
		proxy.ServeHTTP(w, r.WithContext(ctx))
	})
}

// writeMagpieWebProblem 在「magpie 没有网页界面」或「连不上」时给出能照着做的提示。
//
// 之前这里直接回 502 + dial 错误原文，而 magpie 的页面会把它当成某个接口的
// 错误消息显示（「无法加载插件：无法连接 magpie 网关：dial tcp …」），看起来像
// magpie 坏了。实际上多半只是网页端口没开或换了端口。
func writeMagpieWebProblem(w http.ResponseWriter, r *http.Request, ep webEndpoint, detail string) {
	hint := "magpie 没有开启网页界面。请在 magpie 应用里打开「设置 › 网络与共享 › 浏览器访问」，" +
		"或者在「版本管理」里由鹊桥启动一个 magpie 版本（控制台会指定网页端口）。"
	if ep.ok() {
		hint = "magpie 的网页界面没有在 127.0.0.1:" + strconv.Itoa(ep.Port) + " 上响应，它可能刚重启或换了端口。"
	}
	if detail != "" {
		hint += "\n" + detail
	}

	path := strings.TrimPrefix(r.URL.Path, magpieWebPath)
	if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/api") {
		// 页面里的 fetch 会读 error 字段并直接显示，给 JSON 比给 HTML 清楚。
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": hint})
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusBadGateway)
	_, _ = io.WriteString(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">`+
		`<meta name="viewport" content="width=device-width,initial-scale=1">`+
		`<title>magpie 网页界面不可用</title></head>`+
		`<body style="margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;`+
		`background:#0f0f13;color:#e6e6ec;font:14px/1.7 system-ui,-apple-system,'Segoe UI',sans-serif">`+
		`<div style="max-width:34rem;padding:2rem">`+
		`<h1 style="font-size:1.05rem;margin:0 0 .75rem;color:#a5b4fc">magpie 网页界面不可用</h1>`+
		`<p style="margin:0;color:#b9b9c6;white-space:pre-wrap">`+htmlEscape(hint)+`</p>`+
		`</div></body></html>`)
}

// htmlEscape 只转义提示里可能出现的尖括号与 &，避免破坏这段静态页面。
func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// rewriteMagpieResponse 给 magpie 的网页资源补上子路径前缀。
//
// 只做两件事：
//  1. HTML 注入 <base href="<prefix>/">，让所有相对路径（magpie 的 src/href
//     全是相对的）落到挂载点下；
//  2. 改写脚本里写死的 "/api/..."（实测 app.js 14 处、omarchy.js 1 处），
//     否则它们会打到飞牛根路径上 404。
func rewriteMagpieResponse(resp *http.Response, prefix string) error {
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		// 重定向到 magpie 的绝对路径时补前缀，否则会跳出挂载点。
		if loc := resp.Header.Get("Location"); strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") {
			resp.Header.Set("Location", prefix+loc)
		}
		return nil
	}
	ct := resp.Header.Get("Content-Type")
	kind := ""
	switch {
	case strings.Contains(ct, "text/html"):
		kind = "html"
	case strings.Contains(ct, "javascript"), strings.Contains(ct, "ecmascript"):
		kind = "js"
	case strings.Contains(ct, "text/css"):
		kind = "css"
	}
	if kind == "" || resp.Header.Get("Content-Encoding") != "" {
		return nil
	}
	// 只处理中小体积资源；i18n.js 有 2.7MB，也一起处理（它不含 /api/，
	// 但保持逻辑统一，代价只是一次内存拷贝）。
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	resp.Body.Close()
	if err != nil {
		return err
	}
	out := rewriteMagpieBody(body, kind, prefix)
	resp.Body = io.NopCloser(bytes.NewReader(out))
	resp.ContentLength = int64(len(out))
	resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
	return nil
}

func rewriteMagpieBody(body []byte, kind, prefix string) []byte {
	switch kind {
	case "html":
		s := string(body)
		// 先补写死的根绝对路径（magpie 目前没有，留着以防升级后出现），
		// 再插 <base> —— 顺序不能反，否则刚插进去的 <base href="/..."> 会被
		// 上面的替换再补一次前缀，变成 /app/magpiebridge/magpie/app/magpiebridge/magpie/。
		s = strings.ReplaceAll(s, `href="/`, `href="`+prefix+`/`)
		s = strings.ReplaceAll(s, `src="/`, `src="`+prefix+`/`)
		tag := `<base href="` + prefix + `/">`
		if i := strings.Index(strings.ToLower(s), "<head"); i >= 0 {
			if j := strings.Index(s[i:], ">"); j >= 0 {
				at := i + j + 1
				s = s[:at] + tag + s[at:]
			}
		} else {
			s = tag + s
		}
		return []byte(s)
	case "js":
		s := string(body)
		s = strings.ReplaceAll(s, `"/api/`, `"`+prefix+`/api/`)
		s = strings.ReplaceAll(s, `'/api/`, `'`+prefix+`/api/`)
		s = strings.ReplaceAll(s, "`/api/", "`"+prefix+"/api/")
		return []byte(s)
	case "css":
		s := string(body)
		s = strings.ReplaceAll(s, `url(/`, `url(`+prefix+`/`)
		return []byte(s)
	}
	return body
}
