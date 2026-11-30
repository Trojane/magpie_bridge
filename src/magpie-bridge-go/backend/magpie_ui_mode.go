package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// 这里处理 magpie 网页界面的「形态」：完整模式 / 网关模式 / 自动。
//
// magpie 的网关模式不是编译期或命令行开关，而是它自己 settings.json 里的一个
// 字段 gatewayMode（"on"/"off"/"" 自动）。判定顺序（magpie internal/gui/gatewaymode.go）：
//  1. settings 里显式写了 "on"/"off" 就用它；
//  2. 否则 magpie web --gateway；
//  3. 否则本机没检测到任何 agent（agentsHere() 为假）；
//  4. 否则完整模式。
//
// NAS 上通常一个 agent 都没装，于是 magpie web 自动落进网关模式：侧栏少了
// Agents 与 Library 的子页，用户会以为「Linux 版功能少了」。控制台的做法是
// 拉起 magpie 之后，用网页端的 POST /api/settings/gateway-mode 把形态写进
// magpie 自己的设置，默认写 "off"（完整模式）。
//
// 注意这个接口属于 magpie 的网页服务（--addr 那个端口），不是网关 /v1/*，
// 所以要走网页端口 + magpie_web_<网页端口> cookie。

// gatewayModePath 是 magpie 网页端设置界面形态的接口。
const gatewayModePath = "/api/settings/gateway-mode"

// applyGatewayMode 把形态写进 magpie 的设置。mode 取 "on"/"off"/""。
func applyGatewayMode(cfg Config, mode string) error {
	body, err := json.Marshal(map[string]string{"mode": mode})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, cfg.magpieWebURL()+gatewayModePath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.MagpieKey != "" {
		req.Header.Set("Cookie", magpieWebCookie(cfg)+"="+cfg.MagpieKey)
	}
	client := httpClientFor(cfg, 10*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("magpie 返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

// applyUIMode 按当前配置把形态同步给正在运行的 magpie。
// 失败只记日志：形态是「锦上添花」，不能因为它没写进去就说 magpie 启动失败。
func (s *server) applyUIMode() {
	cfg := s.store.Get()
	mode := cfg.gatewayModeSetting()
	if err := applyGatewayMode(cfg, mode); err != nil {
		logWarn("设置 magpie 界面形态失败：%v", err)
		return
	}
	logInfo("magpie 界面形态：%s", uiModeLabel(cfg.magpieUIMode()))
}

// uiModeLabel 给日志用的中文名。
func uiModeLabel(mode string) string {
	switch mode {
	case uiModeGateway:
		return "网关模式"
	case uiModeAuto:
		return "自动"
	default:
		return "完整模式"
	}
}
