package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// AccessRecord 是「访问 magpie 的记录」：谁（客户端 IP + agent）在什么时候调过网关。
//
// 数据来自 magpie 自己写的 usage.jsonl（每行一次调用，含 client_ip），
// 而不是控制台的访问日志 —— 控制台由飞牛网关统一鉴权，它自己的访问没有观察价值。
type AccessRecord struct {
	ID         string    `json:"id"`
	IP         string    `json:"ip"`
	Agent      string    `json:"agent"`      // agent 标识，如 opencode
	AgentLabel string    `json:"agentLabel"` // 展示名，如 OpenCode
	LastSeen   time.Time `json:"lastSeen"`
	Count      int       `json:"count"`
	LastModel  string    `json:"lastModel"`
	LastStatus int       `json:"lastStatus"`
}

const (
	accessLimit     = 10
	accessTailBytes = 512 * 1024
)

// accessTailRow 只解析用得到的字段；magpie 的 usage.jsonl 字段很多，多余字段忽略。
type accessTailRow struct {
	T        string         `json:"t"`
	ClientIP magpieClientIP `json:"client_ip"`
	Agent    string         `json:"agent"`
	Model    string         `json:"model"`
	Status   int            `json:"status"`
}

// magpieClientIP 兼容两种写法：新版 magpie 写成字符串 "127.0.0.1"，旧版/部分平台写成数组
// ["127.0.0.1"]。若当成纯 string 解析，数组会整行反序列化失败、被静默跳过，
// 导致「访问记录始终为空」。这里两种都接，取第一个。
type magpieClientIP string

func (c *magpieClientIP) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*c = magpieClientIP(strings.TrimSpace(s))
		return nil
	}
	var arr []string
	if err := json.Unmarshal(b, &arr); err == nil {
		if len(arr) > 0 {
			*c = magpieClientIP(strings.TrimSpace(arr[0]))
		}
		return nil
	}
	*c = ""
	return nil
}

func (s *server) magpieAccess() []AccessRecord {
	cfg := s.store.Get()
	if cfg.MagpieDataDir == "" {
		return []AccessRecord{}
	}
	path := filepath.Join(cfg.MagpieDataDir, "usage.jsonl")
	rows, err := readAccessTail(path, accessTailBytes)
	if err != nil {
		if !os.IsNotExist(err) {
			logWarn("读取 magpie 访问记录失败：%v", err)
		}
		return []AccessRecord{}
	}

	type agg struct {
		rec AccessRecord
	}
	byKey := map[string]*agg{}
	for _, row := range rows {
		ip := strings.TrimSpace(string(row.ClientIP))
		if ip == "" {
			ip = "未知"
		}
		agent := strings.TrimSpace(row.Agent)
		if agent == "" {
			agent = "unknown"
		}
		// 按 agent 优先聚合：magpie 网关不信任转发头，client_ip 恒为回环地址
		// （127.0.0.1 或反代地址），按 IP 分组永远只有一条；真正区分客户端靠 agent 字段。
		key := agent + "\x00" + ip
		a, ok := byKey[key]
		if !ok {
			a = &agg{rec: AccessRecord{
				ID:         shortHash(key),
				IP:         ip,
				Agent:      agent,
				AgentLabel: agentLabel(agent),
			}}
			byKey[key] = a
		}
		a.rec.Count++
		if ts, err := time.Parse(time.RFC3339Nano, row.T); err == nil {
			if ts.After(a.rec.LastSeen) {
				a.rec.LastSeen = ts
				a.rec.LastModel = row.Model
				a.rec.LastStatus = row.Status
			}
		}
	}

	out := make([]AccessRecord, 0, len(byKey))
	for _, a := range byKey {
		out = append(out, a.rec)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].LastSeen.Equal(out[j].LastSeen) {
			return out[i].LastSeen.After(out[j].LastSeen)
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > accessLimit {
		out = out[:accessLimit]
	}
	return out
}

// readAccessTail 只读文件末尾一段，避免把几十万行的 usage.jsonl 全读进内存。
func readAccessTail(path string, maxBytes int64) ([]accessTailRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()
	start := size - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	text := string(buf)
	// 从中间截断时，第一行多半是半截 JSON，丢掉。
	if start > 0 {
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		}
	}
	lines := strings.Split(text, "\n")
	out := make([]accessTailRow, 0, len(lines))
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var row accessTailRow
		if err := json.Unmarshal([]byte(ln), &row); err != nil {
			continue // 半行/损坏行直接跳过，不影响整体
		}
		out = append(out, row)
	}
	return out, nil
}

// agentLabel 把 magpie 的 agent 标识换成好读的名字。
func agentLabel(id string) string {
	switch strings.ToLower(id) {
	case "opencode":
		return "OpenCode"
	case "claude", "claudecode":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "dsh", "deepseek":
		return "DeepSeek Harness"
	case "pi":
		return "Pi"
	case "qoder-cn", "qoder":
		return "Qoder"
	case "workbuddy":
		return "WorkBuddy"
	case "air":
		return "Air"
	case "go-http-client":
		return "Go 客户端"
	case "curl":
		return "curl"
	case "unknown":
		return "未知客户端"
	}
	if id == "" {
		return "未知客户端"
	}
	return id
}

func shortHash(s string) string {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	const hexdigits = "0123456789abcdef"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = hexdigits[h&0xf]
		h >>= 4
	}
	return string(b)
}

// ---------- SSE ----------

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
