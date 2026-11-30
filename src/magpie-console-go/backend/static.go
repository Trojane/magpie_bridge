package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"embed"
)

//go:embed all:embed
var embedded embed.FS

// spaHandler 提供内嵌的前端资源。
// base 前缀由控制台自身决定（默认挂在 /），飞牛网关反代时可能是 /app/magpieconsole。
func (s *server) spaHandler() http.Handler {
	fsys, err := fs.Sub(embedded, "embed")
	if err != nil {
		fsys = embedded
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := s.baseURL
		p := r.URL.Path
		if base != "" && strings.HasPrefix(p, base) {
			p = strings.TrimPrefix(p, base)
			if p == "" {
				p = "/"
			}
		}
		reqPath := strings.TrimPrefix(p, "/")
		if reqPath == "" {
			reqPath = "index.html"
		}
		if b, err := fs.ReadFile(fsys, reqPath); err == nil {
			if reqPath == "index.html" && base != "" {
				b = rewriteIndexBase(b, base)
			}
			if strings.HasPrefix(reqPath, "assets/") && acceptsGzip(r) {
				if gz, gzErr := fs.ReadFile(fsys, reqPath+".gz"); gzErr == nil {
					w.Header().Set("Content-Encoding", "gzip")
					serveBytes(w, r, reqPath, gz)
					return
				}
			}
			serveBytes(w, r, reqPath, b)
			return
		}
		// SPA 回退：非 /api 路径都交给前端路由
		if strings.HasPrefix(p, "/api/") {
			writeErr(w, http.StatusNotFound, "接口不存在")
			return
		}
		if b, err := fs.ReadFile(fsys, "index.html"); err == nil {
			if base != "" {
				b = rewriteIndexBase(b, base)
			}
			serveBytes(w, r, "index.html", b)
			return
		}
		http.NotFound(w, r)
	})
}

func rewriteIndexBase(body []byte, base string) []byte {
	s := string(body)
	s = strings.ReplaceAll(s, `src="./assets/`, `src="`+base+`/assets/`)
	s = strings.ReplaceAll(s, `href="./assets/`, `href="`+base+`/assets/`)
	headTag := `<base href="` + base + `/">`
	if idx := strings.Index(strings.ToLower(s), "<head"); idx != -1 {
		if ci := strings.Index(s[idx:], ">"); ci != -1 {
			pos := idx + ci + 1
			return []byte(s[:pos] + headTag + s[pos:])
		}
	}
	return []byte(headTag + s)
}

func acceptsGzip(r *http.Request) bool {
	wildcard := -1.0
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		if len(fields) == 0 {
			continue
		}
		name := strings.TrimSpace(fields[0])
		q := 1.0
		for _, f := range fields[1:] {
			f = strings.TrimSpace(f)
			if len(f) >= 2 && strings.EqualFold(f[:2], "q=") {
				if v, err := strconv.ParseFloat(strings.TrimSpace(f[2:]), 64); err == nil {
					q = v
				}
			}
		}
		if strings.EqualFold(name, "gzip") {
			return q > 0
		}
		if name == "*" {
			wildcard = q
		}
	}
	return wildcard > 0
}

func serveBytes(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	if ct := mimeTypeByExt(path.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Vary", "Accept-Encoding")
	} else {
		etag := etagOf(data)
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache")
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

func etagOf(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

func etagMatches(header, etag string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.TrimSpace(part) == etag {
			return true
		}
	}
	return false
}

func mimeTypeByExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".txt", ".log":
		return "text/plain; charset=utf-8"
	case ".map":
		return "application/json; charset=utf-8"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return ""
}

// ensure embed 目录在仓库里至少有一个文件，否则 go:embed 编译失败。
var _ = bytes.MinRead
var _ = time.Now
