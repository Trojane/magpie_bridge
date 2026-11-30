package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "magpie_console_session"
	// 会话有效期。参考实现用 4 小时；控制台是低频使用的管理界面，
	// 12 小时更省事，同时仍会在关闭浏览器后由 cookie 自身失效兜底。
	sessionTTL = 12 * time.Hour
)

type session struct {
	Key      string
	Created  time.Time
	LastSeen time.Time
}

type sessionStore struct {
	mu       sync.Mutex
	byID     map[string]*session
	secret   []byte
	ttl      time.Duration
	onChange func()
}

func newSessionStore(secret string) *sessionStore {
	return &sessionStore{byID: map[string]*session{}, secret: []byte(secret), ttl: sessionTTL}
}

func (s *sessionStore) create() string {
	id := randomHex(24)
	s.mu.Lock()
	s.byID[id] = &session{Key: randomHex(16), Created: time.Now(), LastSeen: time.Now()}
	s.mu.Unlock()
	return id
}

func (s *sessionStore) get(id string) (*session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	if !ok {
		return nil, false
	}
	if time.Since(sess.LastSeen) > s.ttl {
		delete(s.byID, id)
		return nil, false
	}
	sess.LastSeen = time.Now()
	return sess, true
}

func (s *sessionStore) drop(id string) {
	s.mu.Lock()
	delete(s.byID, id)
	s.mu.Unlock()
}

// sign 生成 cookie 值：<id>.<hmac(id)>。签名让「猜一个 id」不可能生效，
// 即使 id 是随机 24 字节也不依赖这一点。
func (s *sessionStore) sign(id string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(id))
	return id + "." + hex.EncodeToString(mac.Sum(nil)[:16])
}

func (s *sessionStore) unsign(v string) (string, bool) {
	i := strings.LastIndexByte(v, '.')
	if i <= 0 {
		return "", false
	}
	id, sig := v[:i], v[i+1:]
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(id))
	want := hex.EncodeToString(mac.Sum(nil)[:16])
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return "", false
	}
	return id, true
}

// currentSession 从请求里取出有效会话。
func (s *sessionStore) currentSession(r *http.Request) (*session, string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, "", false
	}
	id, ok := s.unsign(c.Value)
	if !ok {
		return nil, "", false
	}
	sess, ok := s.get(id)
	if !ok {
		return nil, "", false
	}
	return sess, id, true
}

// ---------- 登录限速 ----------

type limiter struct {
	mu     sync.Mutex
	byIP   map[string]*attempt
	max    int
	window time.Duration
}

type attempt struct {
	count int
	since time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{byIP: map[string]*attempt{}, max: max, window: window}
}

// allow 返回是否放行，以及需要等待的秒数。
func (l *limiter) allow(ip string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.byIP[ip]
	if !ok || time.Since(a.since) > l.window {
		l.byIP[ip] = &attempt{count: 1, since: time.Now()}
		return true, 0
	}
	if a.count >= l.max {
		wait := int(l.window.Seconds() - time.Since(a.since).Seconds())
		if wait < 1 {
			wait = 1
		}
		return false, wait
	}
	a.count++
	return true, 0
}

func (l *limiter) reset(ip string) {
	l.mu.Lock()
	delete(l.byIP, ip)
	l.mu.Unlock()
}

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

func base64Std(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
