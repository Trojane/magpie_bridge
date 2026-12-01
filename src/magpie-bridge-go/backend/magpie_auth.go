package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
// 密钥来源，按可靠性排序：
//  1. 用户在设置页手填的 magpie 网关密钥（cfg.MagpieGatewayKey）—— magpie 跑在
//     容器里时，宿主机往往根本看不到容器的数据目录，只能手填。magpie 网页
//     「Gateway › Gateway keys」能生成，或者 `docker exec magpie magpie gateway-key add`。
//  2. magpie 数据目录里 settings.json 的 lanKey（magpie 自己生成的 LAN 密钥）。
//  3. 数据目录里 caller-keys.json 的第一个可用条目。
//
// 关于 caller-keys.json 的字段（magpie internal/access/access.go 的 Key 结构）：
// 关闭某个密钥是 `off: true`，不是 `disabled`；吊销是把 secret 换成
// `sk-magpie-revoked-` 前缀，不是单独一个 `revoked` 字段。早期版本按
// disabled/revoked 判断，等于永远认为条目可用，会挑到已经关掉的密钥。

// magpieGatewayKey 返回一个可用的 magpie 网关密钥；读不到就返回空串
// （那就退回「回环免密」的老路径）。
func magpieGatewayKey(cfg Config) string {
	if k := strings.TrimSpace(cfg.MagpieGatewayKey); k != "" {
		return k
	}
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
//
// 不再要求 lan == true：lanKey 存在就说明 magpie 生成过这把密钥，它一定是
// enabled 的；lan 只表示「是否对局域网共享」，而容器场景下控制台正是被当成
// 远端的那一方，不该因为它关着就把密钥丢掉。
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
	key := strings.TrimSpace(s.LANKey)
	if strings.HasPrefix(key, revokedSecretPrefix) {
		return ""
	}
	return key
}

// revokedSecretPrefix 是 magpie 吊销密钥时给 secret 加的前缀。
const revokedSecretPrefix = "sk-magpie-revoked-"

// firstCallerKey 读 caller-keys.json 里第一个可用的条目。
func firstCallerKey(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var keys []struct {
		Secret string `json:"secret"`
		Off    bool   `json:"off"`
	}
	if json.Unmarshal(b, &keys) != nil {
		return ""
	}
	for _, k := range keys {
		secret := strings.TrimSpace(k.Secret)
		if secret == "" || k.Off || strings.HasPrefix(secret, revokedSecretPrefix) {
			continue
		}
		return secret
	}
	return ""
}
