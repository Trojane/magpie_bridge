package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type server struct {
	store   *ConfigStore
	client  *MagpieClient
	mgr     *MagpieManager
	sessions *sessionStore
	loginLim *limiter
	baseURL  string
}

func newServer(store *ConfigStore) *server {
	client := newMagpieClient(store)
	mgr := newMagpieManager(store, client)
	magpieMgr = mgr
	return &server{
		store:    store,
		client:   client,
		mgr:      mgr,
		sessions: newSessionStore(store.Get().SessionSecret),
		loginLim: newLimiter(8, 5*time.Minute),
	}
}

// routes 组装全部 HTTP 路由。
func (s *server) routes() http.Handler {
	mux := http.NewServeMux()

	// ---- 公开 ----
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /api/session", s.handleSession)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)

	// ---- 需要登录 ----
	auth := s.requireAuth
	mux.Handle("GET /api/overview", auth(http.HandlerFunc(s.handleOverview)))
	mux.Handle("GET /api/status", auth(http.HandlerFunc(s.handleStatus)))
	mux.Handle("GET /api/status/stream", auth(http.HandlerFunc(s.handleStatusStream)))
	mux.Handle("POST /api/magpie/start", auth(http.HandlerFunc(s.handleMagpieStart)))
	mux.Handle("POST /api/magpie/stop", auth(http.HandlerFunc(s.handleMagpieStop)))
	mux.Handle("POST /api/magpie/restart", auth(http.HandlerFunc(s.handleMagpieRestart)))

	mux.Handle("GET /api/visitors", auth(http.HandlerFunc(s.handleVisitors)))
	mux.Handle("DELETE /api/visitors/{id}", auth(http.HandlerFunc(s.handleVisitorDelete)))
	mux.Handle("GET /api/visitors/stream", auth(http.HandlerFunc(s.handleVisitorsStream)))

	mux.Handle("GET /api/logs", auth(http.HandlerFunc(s.handleLogs)))
	mux.Handle("GET /api/logs/stream", auth(http.HandlerFunc(s.handleLogsStream)))
	mux.Handle("GET /api/logs/download", auth(http.HandlerFunc(s.handleLogsDownload)))

	mux.Handle("GET /api/usage", auth(http.HandlerFunc(s.handleUsage)))
	mux.Handle("GET /api/usage/requests", auth(http.HandlerFunc(s.handleUsageRequests)))
	mux.Handle("GET /api/quotas", auth(http.HandlerFunc(s.handleQuotas)))
	mux.Handle("GET /api/accounts", auth(http.HandlerFunc(s.handleAccounts)))
	mux.Handle("GET /api/models", auth(http.HandlerFunc(s.handleModels)))

	mux.Handle("GET /api/settings", auth(http.HandlerFunc(s.handleSettingsGet)))
	mux.Handle("PUT /api/settings", auth(http.HandlerFunc(s.handleSettingsPut)))
	mux.Handle("POST /api/settings/password", auth(http.HandlerFunc(s.handlePasswordChange)))

	mux.Handle("GET /api/directories", auth(http.HandlerFunc(s.handleDirectories)))
	mux.Handle("POST /api/directories", auth(http.HandlerFunc(s.handleDirectoryAdd)))
	mux.Handle("DELETE /api/directories/{id}", auth(http.HandlerFunc(s.handleDirectoryRemove)))
	mux.Handle("POST /api/directories/workspace", auth(http.HandlerFunc(s.handleWorkspaceSet)))

	mux.Handle("GET /api/backups", auth(http.HandlerFunc(s.handleBackups)))
	mux.Handle("POST /api/backups", auth(http.HandlerFunc(s.handleBackupCreate)))
	mux.Handle("POST /api/backups/restore", auth(http.HandlerFunc(s.handleBackupRestore)))
	mux.Handle("DELETE /api/backups/{name}", auth(http.HandlerFunc(s.handleBackupDelete)))

	mux.Handle("GET /api/update", auth(http.HandlerFunc(s.handleUpdateInfo)))

	// ---- 前端静态资源 ----
	mux.Handle("/", s.spaHandler())
	return mux
}

// requireAuth 校验会话；未登录返回 401，由前端跳登录页。
func (s *server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _, ok := s.sessions.currentSession(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		// 记录访问者（登录用户的每次 API 请求都算一次访问，但 touch 内部会合并）。
		visitors.touch(clientIP(r), r.UserAgent())
		ctx := context.WithValue(r.Context(), sessionCtxKey{}, sess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type sessionCtxKey struct{}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": consoleVersion,
		"time":    time.Now().Format(time.RFC3339),
	})
}

// handleSession 告诉前端：是否已登录、是否首次安装（用默认密码）。
func (s *server) handleSession(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.sessions.currentSession(r)
	cfg := s.store.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": ok,
		"defaultPassword": verifyPassword(defaultPassword, cfg.Password),
		"version": consoleVersion,
	})
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if ok, wait := s.loginLim.allow(ip); !ok {
		writeErr(w, http.StatusTooManyRequests, "尝试次数过多，请 "+itoa(wait)+" 秒后再试")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	cfg := s.store.Get()
	if !verifyPassword(body.Password, cfg.Password) {
		logWarn("登录失败：来自 %s", ip)
		writeErr(w, http.StatusUnauthorized, "密码不正确")
		return
	}
	s.loginLim.reset(ip)
	id := s.sessions.create()
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    s.sessions.sign(id),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
		Secure:   isHTTPS(r),
	})
	visitors.touch(ip, r.UserAgent())
	logInfo("登录成功：来自 %s", ip)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if id, ok := s.sessions.unsign(c.Value); ok {
			s.sessions.drop(id)
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, MaxAge: -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// ---------- 通用小工具 ----------

func decodeJSON(r *http.Request, v any) error {
	defer io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
