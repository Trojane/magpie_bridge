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
	key   string
	http  *http.Client
	store *ConfigStore
}

func newMagpieClient(store *ConfigStore) *MagpieClient {
	cfg := store.Get()
	return &MagpieClient{
		base:  cfg.MagpieURL,
		key:   cfg.MagpieKey,
		store: store,
		http:  &http.Client{Timeout: 20 * time.Second},
	}
}

// refresh 在每次请求前重新读配置，这样设置页改完地址/密钥立刻生效，不用重启。
func (c *MagpieClient) refresh() {
	cfg := c.store.Get()
	c.base = cfg.MagpieURL
	c.key = cfg.MagpieKey
}

func (c *MagpieClient) do(ctx context.Context, method, path string, out any) error {
	c.refresh()
	url := c.base + path
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return err
	}
	if c.key != "" {
		// magpie 的网关密钥接受 Bearer；本地回环通常不需要。
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("连接 magpie 失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("magpie 拒绝了访问（%d）：请检查网关密钥", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("magpie 返回 %d：%s", resp.StatusCode, strings.TrimSpace(truncate(string(body), 300)))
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
	Unpriced          float64         `json:"unpriced"`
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
	RouteID     int64   `json:"route_id"`
	T           string  `json:"t"`
	Agent       string  `json:"agent"`
	AgentName   string  `json:"agentName"`
	Provider    string  `json:"provider"`
	ProviderName string `json:"providerName"`
	Model       string  `json:"model"`
	Req         string  `json:"req"`
	Served      string  `json:"served"`
	In          int64   `json:"in"`
	Out         int64   `json:"out"`
	CacheRead   int64   `json:"cache_read"`
	CacheWrite  int64   `json:"cache_write"`
	Reasoning   int64   `json:"reasoning"`
	Effort      string  `json:"effort"`
	Ms          int64   `json:"ms"`
	TTFTMs      int64   `json:"ttft_ms"`
	Status      int     `json:"status"`
	EP          string  `json:"ep"`
	Stop        string  `json:"stop"`
	Session     string  `json:"session"`
	Credits     float64 `json:"credits"`
	Cost        float64 `json:"cost"`
	Priced      bool    `json:"priced"`
	Access      string  `json:"access"`
	Icon        string  `json:"icon"`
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
	ID             string   `json:"id"`
	DisplayName    string   `json:"display_name"`
	OwnedBy        string   `json:"owned_by"`
	MagpieLabel    string   `json:"magpie_label"`
	ContextLength  int      `json:"context_length"`
	MaxOutput      int      `json:"max_output_tokens"`
	Modalities     []string `json:"modalities"`
	ToolCall       bool     `json:"tool_call"`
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
		Rows []RequestRow `json:"rows"`
		Period string     `json:"period"`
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
	c.refresh()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v1/magpie/statusline", nil)
	if err != nil {
		return "", err
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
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
		return "", fmt.Errorf("magpie 返回 %d", resp.StatusCode)
	}
	return strings.TrimSpace(string(b)), nil
}

// Ping 只做一次很轻的探活，用于概览页的「服务状态」。
func (c *MagpieClient) Ping(ctx context.Context) error {
	c.refresh()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/", nil)
	if err != nil {
		return err
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

var errMagpieNotFound = errors.New("未找到 magpie 可执行文件")
