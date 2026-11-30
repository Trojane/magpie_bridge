package main

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Visitor 是「访问列表」里的一条记录：谁、从哪个 IP、什么时候来过。
// 只保留最近 10 条（与参考实现一致），不做内部滚动，由页面整体滚动。
type Visitor struct {
	ID         string    `json:"id"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"userAgent"`
	LastAccess time.Time `json:"lastAccess"`
	FirstSeen  time.Time `json:"firstSeen"`
	Count      int       `json:"count"`
	Self       bool      `json:"self"` // 是否为当前请求方
}

const visitorLimit = 10

type visitorStore struct {
	mu   sync.Mutex
	list []Visitor
	subs map[chan struct{}]struct{}
}

var visitors = &visitorStore{subs: map[chan struct{}]struct{}{}}

// touch 记录一次访问。同一 IP + 同一 UA 视为同一个访客，只更新最近访问时间。
func (v *visitorStore) touch(ip, ua string) {
	if ip == "" {
		return
	}
	ua = strings.TrimSpace(ua)
	now := time.Now()
	v.mu.Lock()
	defer v.mu.Unlock()

	for i := range v.list {
		if v.list[i].IP == ip && v.list[i].UserAgent == ua {
			v.list[i].LastAccess = now
			v.list[i].Count++
			v.sortLocked()
			// 刻意不 notify：访问者本来就会为每个 API 请求 touch 一次，
			// 如果这里推事件，前端收到后又要拉一次列表（又是一次 touch），
			// 就会形成「推送 → 拉取 → 推送」的死循环。列表变化由
			// handleVisitorsStream 的定时推送兜住。
			return
		}
	}
	v.list = append(v.list, Visitor{
		ID:         randomHex(8),
		IP:         ip,
		UserAgent:  ua,
		LastAccess: now,
		FirstSeen:  now,
		Count:      1,
	})
	v.sortLocked()
	// 超出上限时删最久远的（排序后末尾）。
	for len(v.list) > visitorLimit {
		v.list = v.list[:visitorLimit]
	}
	v.notifyLocked()
}

func (v *visitorStore) sortLocked() {
	sort.SliceStable(v.list, func(i, j int) bool {
		if !v.list[i].LastAccess.Equal(v.list[j].LastAccess) {
			return v.list[i].LastAccess.After(v.list[j].LastAccess)
		}
		return v.list[i].ID < v.list[j].ID
	})
}

func (v *visitorStore) notifyLocked() {
	for ch := range v.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// listAll 返回副本，并标记出「当前请求方」。
func (v *visitorStore) listAll(selfIP string) []Visitor {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]Visitor, 0, len(v.list))
	for _, it := range v.list {
		it.Self = it.IP == selfIP
		out = append(out, it)
	}
	return out
}

func (v *visitorStore) remove(id string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i := range v.list {
		if v.list[i].ID == id {
			v.list = append(v.list[:i], v.list[i+1:]...)
			v.notifyLocked()
			return true
		}
	}
	return false
}

func (v *visitorStore) subscribe() (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	v.mu.Lock()
	v.subs[ch] = struct{}{}
	v.mu.Unlock()
	return ch, func() {
		v.mu.Lock()
		delete(v.subs, ch)
		v.mu.Unlock()
	}
}

// ---------- 用户代理归类 ----------

// uaLabel 把 UA 归成「浏览器 · 系统」这样的短标签，比原始 UA 好读得多。
func uaLabel(ua string) string {
	if ua == "" {
		return "未知客户端"
	}
	browser := ""
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/"), strings.Contains(ua, "Opera"):
		browser = "Opera"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	case strings.Contains(ua, "curl/"), strings.Contains(ua, "Wget"):
		browser = "命令行"
	default:
		browser = "其他"
	}
	osName := ""
	switch {
	case strings.Contains(ua, "Android"):
		osName = "Android"
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"):
		osName = "iOS"
	case strings.Contains(ua, "Windows"):
		osName = "Windows"
	case strings.Contains(ua, "Mac OS X"), strings.Contains(ua, "Macintosh"):
		osName = "macOS"
	case strings.Contains(ua, "Linux"):
		osName = "Linux"
	}
	// 飞牛 App 内嵌 WebView
	if strings.Contains(ua, "fnos") || strings.Contains(ua, "FnOS") || strings.Contains(ua, "Trim") {
		return "飞牛 App"
	}
	if osName == "" {
		return browser
	}
	return browser + " · " + osName
}

// sseWriter 是一层薄封装：发事件 + 心跳。
type sseWriter struct {
	w  http.ResponseWriter
	fl http.Flusher
}

func newSSE(w http.ResponseWriter) (*sseWriter, bool) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	// 关掉反代缓冲：飞牛网关 / nginx 默认会把 SSE 攒成一批再发，
	// 表现为「30 秒才出结果」。X-Accel-Buffering 对 nginx 有效。
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	return &sseWriter{w: w, fl: fl}, true
}

func (s *sseWriter) event(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(s.w, "event: "+name+"\ndata: "); err != nil {
		return err
	}
	if _, err := s.w.Write(b); err != nil {
		return err
	}
	if _, err := io.WriteString(s.w, "\n\n"); err != nil {
		return err
	}
	s.fl.Flush()
	return nil
}

func (s *sseWriter) comment(text string) {
	io.WriteString(s.w, ": "+text+"\n\n")
	s.fl.Flush()
}
