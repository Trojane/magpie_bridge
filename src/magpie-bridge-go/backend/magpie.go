package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// MagpieClient 是访问 magpie 网关 HTTP API 的客户端。
// 控制台自己不发推理请求，只读状态类接口（usage / quotas / accounts / models / trace）。
type MagpieClient struct {
	base  string
	http  *http.Client
	store *ConfigStore
}

func newMagpieClient(store *ConfigStore) *MagpieClient {
	cfg := store.Get()
	// 连 magpie 的客户端绝不走代理：目标永远是回环地址，走了代理反而会被
	// 代理加上 X-Forwarded-For 之类的头，magpie 就会把控制台当远端（见
	// authorize 里的说明）。HttpProxy / MagpieProxy 只用于下载与 magpie 子进程。
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &MagpieClient{
		base:  cfg.magpieURL(),
		store: store,
		http:  &http.Client{Transport: tr, Timeout: 20 * time.Second},
	}
}

// refresh 在每次请求前重新读配置，这样设置页改完端口立刻生效，不用重启。
func (c *MagpieClient) refresh() {
	c.base = c.store.Get().magpieURL()
}

// magpieHTTPError 是「连上了、但 magpie 回了错误状态码」。
//
// 上层要靠它区分两件完全不同的事：连不上（网关没跑）与连上了但被拒
// （401 没密钥、429 被限流）。后者说明 magpie 明明在运行。
type magpieHTTPError struct {
	Status int
	Msg    string
}

func (e *magpieHTTPError) Error() string {
	if e.Msg == "" {
		return fmt.Sprintf("magpie 返回 %d", e.Status)
	}
	return fmt.Sprintf("magpie 返回 %d：%s", e.Status, e.Msg)
}

func (c *MagpieClient) do(ctx context.Context, method, path string, out any) error {
	cfg := c.store.Get()
	c.base = cfg.magpieURL()
	url := c.base + path
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	// 带上 magpie 自己的网关密钥。
	//
	// 本机上 magpie 对回环请求免密，不带也行；但 NAS 上 magpie 常常跑在网桥
	// 后面，看到的源地址不是回环，于是把控制台当远端：不带密钥就 401，反复
	// 重试累计 50 次后还会被 429 限流（见 magpie internal/gateway/auththrottle.go，
	// 带有效密钥的请求既不计数也不受影响）。密钥直接从 magpie 数据目录里读，
	// 见 magpie_auth.go。
	c.authorize(req, cfg)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("连接 magpie 失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return &magpieHTTPError{Status: resp.StatusCode, Msg: strings.TrimSpace(truncate(string(body), 300))}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("magpie 返回了无法解析的内容: %w", err)
	}
	return nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ---------- 数据类型（字段名与 magpie 实际返回一致） ----------

type MagpieInfo struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	PID     int      `json:"pid"`
	Serves  string   `json:"serves"`
	Window  bool     `json:"window"`
	Models  int      `json:"models"`
	MCPHub  bool     `json:"mcp_hub"`
	APIs    []string `json:"apis"`
}

type UsageRates struct {
	Input     float64 `json:"input"`
	Output    float64 `json:"output"`
	CacheRead float64 `json:"cache_read"`
}

type Usage struct {
	Period           string          `json:"period"`
	Since            string          `json:"since"`
	Calls            int64           `json:"calls"`
	Errors           int64           `json:"errors"`
	Retried          int64           `json:"retried"`
	Canceled         int64           `json:"canceled"`
	Input            int64           `json:"input"`
	Output           int64           `json:"output"`
	CacheRead        int64           `json:"cache_read"`
	CacheWrite       int64           `json:"cache_write"`
	CacheUnknown     int64           `json:"cache_unknown"`
	CacheUnknownCall int64           `json:"cache_unknown_calls"`
	Reasoning        int64           `json:"reasoning"`
	Cost             float64         `json:"cost"`
	Unpriced         float64         `json:"unpriced"`
	Credits          float64         `json:"credits"`
	Credited         float64         `json:"credited"`
	Timed            int64           `json:"timed"`
	TTFTMs           int64           `json:"ttft_ms"`
	DecodeMs         int64           `json:"decode_ms"`
	DecodeOut        int64           `json:"decode_out"`
	DecodeN          int64           `json:"decode_n"`
	Rates            json.RawMessage `json:"rates"`
}

type RequestRow struct {
	RouteID      int64   `json:"route_id"`
	T            string  `json:"t"`
	Agent        string  `json:"agent"`
	AgentName    string  `json:"agentName"`
	Provider     string  `json:"provider"`
	ProviderName string  `json:"providerName"`
	Model        string  `json:"model"`
	Req          string  `json:"req"`
	Served       string  `json:"served"`
	In           int64   `json:"in"`
	Out          int64   `json:"out"`
	CacheRead    int64   `json:"cache_read"`
	CacheWrite   int64   `json:"cache_write"`
	Reasoning    int64   `json:"reasoning"`
	Effort       string  `json:"effort"`
	Ms           int64   `json:"ms"`
	TTFTMs       int64   `json:"ttft_ms"`
	Status       int     `json:"status"`
	EP           string  `json:"ep"`
	Stop         string  `json:"stop"`
	Session      string  `json:"session"`
	Credits      float64 `json:"credits"`
	Cost         float64 `json:"cost"`
	Priced       bool    `json:"priced"`
	Access       string  `json:"access"`
	Icon         string  `json:"icon"`
}

type QuotaWindow struct {
	Name      string  `json:"name"`
	Used      float64 `json:"used"`
	Remaining float64 `json:"remaining"`
	ResetsAt  string  `json:"resetsAt"`
	Display   string  `json:"display"`
	Amount    float64 `json:"amount"`
	Limit     float64 `json:"limit"`
	Unit      string  `json:"unit"`
	Credits   float64 `json:"credits"`
	RunsOutAt string  `json:"runsOutAt"`
	// runsOut 是「按当前消耗速度还能撑多久」的剩余量（单位同 credits），不是布尔值。
	RunsOut float64 `json:"runsOut"`
}

type Quota struct {
	Provider string        `json:"provider"`
	Name     string        `json:"name"`
	Kind     string        `json:"kind"`
	Plan     string        `json:"plan"`
	User     string        `json:"user"`
	Windows  []QuotaWindow `json:"windows"`
}

type Account struct {
	Provider     string `json:"provider"`
	ProviderName string `json:"providerName"`
	ID           string `json:"id"`
	Pin          string `json:"pin"`
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	On           bool   `json:"on"`
}

type ModelInfo struct {
	ID            string   `json:"id"`
	DisplayName   string   `json:"display_name"`
	OwnedBy       string   `json:"owned_by"`
	MagpieLabel   string   `json:"magpie_label"`
	ContextLength int      `json:"context_length"`
	MaxOutput     int      `json:"max_output_tokens"`
	Modalities    []string `json:"modalities"`
	ToolCall      bool     `json:"tool_call"`
}

// ---------- 具体接口 ----------

func (c *MagpieClient) Info(ctx context.Context) (*MagpieInfo, error) {
	var info MagpieInfo
	if err := c.do(ctx, http.MethodGet, "/", &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (c *MagpieClient) Usage(ctx context.Context, period string) (*Usage, error) {
	if period == "" {
		period = "30d"
	}
	var u Usage
	if err := c.do(ctx, http.MethodGet, "/v1/magpie/usage?period="+period, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (c *MagpieClient) Requests(ctx context.Context, limit int) ([]RequestRow, error) {
	var resp struct {
		Rows   []RequestRow `json:"rows"`
		Period string       `json:"period"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/magpie/usage/requests", &resp); err != nil {
		return nil, err
	}
	rows := resp.Rows
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

func (c *MagpieClient) Quotas(ctx context.Context) ([]Quota, error) {
	var resp struct {
		Data []Quota `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/magpie/quotas", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (c *MagpieClient) Accounts(ctx context.Context) ([]Account, error) {
	var resp struct {
		Data []Account `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/magpie/accounts", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (c *MagpieClient) Models(ctx context.Context) ([]ModelInfo, error) {
	var resp struct {
		Data []ModelInfo `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/models", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (c *MagpieClient) Statusline(ctx context.Context) (string, error) {
	cfg := c.store.Get()
	c.base = cfg.magpieURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v1/magpie/statusline", nil)
	if err != nil {
		return "", err
	}
	c.authorize(req, cfg)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接 magpie 失败: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", &magpieHTTPError{Status: resp.StatusCode, Msg: strings.TrimSpace(truncate(string(b), 300))}
	}
	return strings.TrimSpace(string(b)), nil
}

// Ping 只做一次很轻的探活，用于概览页的「服务状态」。
func (c *MagpieClient) Ping(ctx context.Context) error {
	cfg := c.store.Get()
	c.base = cfg.magpieURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/", nil)
	if err != nil {
		return err
	}
	c.authorize(req, cfg)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 400 {
		return &magpieHTTPError{Status: resp.StatusCode}
	}
	return nil
}

// authorize 给请求带上 magpie 的网关密钥（读不到就不带，退回回环免密）。
func (c *MagpieClient) authorize(req *http.Request, cfg Config) {
	// 明确抹掉可能被中间层注入的「转发」痕迹：magpie 的 local() 只要看到
	// Forwarded / X-Forwarded-For / X-Real-IP / Cf-Connecting-IP / True-Client-IP /
	// Tailscale-User-Login 里任意一个，就把请求当远端（internal/gateway/lan.go）。
	// http.NewRequest 本身不会加这些头，这里清一遍是防 Transport、系统代理或
	// 未来的中间件把它们带上。
	for _, h := range []string{
		"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto",
		"X-Real-IP", "Cf-Connecting-IP", "True-Client-IP", "Tailscale-User-Login",
		"X-Magpie-Page-Port",
	} {
		req.Header.Del(h)
	}
	if key := magpieGatewayKey(cfg); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
}

var errMagpieNotFound = errors.New("未找到 magpie 可执行文件")
