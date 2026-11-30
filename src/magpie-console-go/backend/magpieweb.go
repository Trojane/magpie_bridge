package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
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
func magpieWebCookie(cfg Config) string {
	return "magpie_web_" + strconv.Itoa(cfg.magpieWebPort())
}

// magpieWebHandler 把 <base>/magpie/* 反代到 magpie 自己的网页服务。
func (s *server) magpieWebHandler() http.Handler {
	prefix := s.baseURL + magpieWebPath
	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			cfg := s.store.Get()
			target, err := url.Parse(cfg.magpieWebURL())
			if err != nil {
				return
			}
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.Host = target.Host
			// 剥掉挂载点：magpie 自己不知道被挂在了子路径下。
			req.URL.Path = strings.TrimPrefix(req.URL.Path, magpieWebPath)
			if req.URL.Path == "" {
				req.URL.Path = "/"
			}
			req.Header.Del("Accept-Encoding")
			req.Header.Del("Authorization")
			// magpie 的网页鉴权走 cookie；控制台持有密钥，替用户带上，
			// 这样从飞牛点进来不用再手输一次。
			if cfg.MagpieKey != "" {
				req.Header.Set("Cookie", magpieWebCookie(cfg)+"="+cfg.MagpieKey)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			return rewriteMagpieResponse(resp, prefix)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			writeErr(w, http.StatusBadGateway, "无法连接 magpie 网关："+err.Error())
		},
	}
	return proxy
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
		// 上面的替换再补一次前缀，变成 /app/magpieconsole/magpie/app/magpieconsole/magpie/。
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
