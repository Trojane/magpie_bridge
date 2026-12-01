package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// 为什么需要网关密钥
//
// 控制台和 magpie 在同一台机器上，magpie 对「本机」的请求免密，所以平时裸请求
// 就够。但飞牛 NAS 上 magpie 常常不是直接跑在宿主机的网络命名空间里（容器、
// 或者平台给它单独起的进程），控制台从 127.0.0.1 连过去，magpie 看到的源地址
// 是网桥地址而不是回环 —— 于是它把控制台当成「远端」：
//
//   - 不带密钥 → 401 no API key was sent
//   - 反复不带/带错 → 累计失败超过 authFailBurst（50）后 → 429
//     too many failed authentications; slow down and send an enabled magpie
//     gateway key
//
// 带上一个真正可用的网关密钥就完全不同：magpie 的 auththrottle 只统计
// 「远端 + 没有有效密钥」的请求，带有效密钥的请求既不计数也不受 429 影响
// （见 magpie internal/gateway/auththrottle.go）。
//
// 控制台读得到 magpie 自己的数据目录，密钥就在那里：
//   - settings.json 的 lanKey（magpie 自己生成的 LAN 密钥，一定 enabled）
//   - caller-keys.json 里任意一个带 secret 的条目
//
// 优先用 lanKey：它是 magpie 自己写进去的、与 lanKeyId 对应的那把，最不容易过期。

// magpieGatewayKey 返回一个可用的 magpie 网关密钥；读不到就返回空串
// （那就退回「回环免密」的老路径）。
func magpieGatewayKey(cfg Config) string {
	dir := cfg.MagpieDataDir
	if dir == "" {
		return ""
	}
	if k := lanKeyFromSettings(filepath.Join(dir, "settings.json")); k != "" {
		return k
	}
	return firstCallerKey(filepath.Join(dir, "caller-keys.json"))
}

// lanKeyFromSettings 读 settings.json 里的 lanKey。
func lanKeyFromSettings(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var s struct {
		LAN    bool   `json:"lan"`
		LANKey string `json:"lanKey"`
	}
	if json.Unmarshal(b, &s) != nil {
		return ""
	}
	if !s.LAN {
		return ""
	}
	return s.LANKey
}

// firstCallerKey 读 caller-keys.json 里第一个带 secret 的条目。
func firstCallerKey(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var keys []struct {
		Secret   string `json:"secret"`
		Disabled bool   `json:"disabled"`
		Revoked  bool   `json:"revoked"`
	}
	if json.Unmarshal(b, &keys) != nil {
		return ""
	}
	for _, k := range keys {
		if k.Secret != "" && !k.Disabled && !k.Revoked {
			return k.Secret
		}
	}
	return ""
}
