package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// 为什么要在启动 magpie 之前就写好密钥
//
// 控制台读 magpie 的状态要带一把网关密钥（原因见 magpie_auth.go）。让用户
// 自己去 magpie 网页生成、再复制粘贴过来，是最后才该走的路：多一步操作，
// 而且容器部署时宿主机根本看不到容器的数据目录，复制粘贴反而成了唯一办法。
//
// 更顺的做法是利用 magpie 自己的密钥存储：它就是数据目录下的
// caller-keys.json（magpie internal/access/access.go 的 Path()/load()/save()），
// 每次请求都从文件读，不缓存在内存里。所以控制台可以在拉起 magpie 之前，
// 把一把自己生成的密钥直接写进这个文件，magpie 一启动就认它；magpie 已经
// 在跑时写进去也立刻生效。
//
// 密钥形如 sk-magpie-key-<48 位 hex>，与 magpie 自己 add-key 生成的形式一致
// （internal/access/access.go 的 Prefix + random(24)）。
//
// 文件格式必须原样保留：caller-keys.json 里的条目可能带 limit、models、
// accounts、expires 等控制台不认识的字段，所以这里按 json.RawMessage 逐条
// 保留原文，只增删控制台自己那一把。

// generatedKeyPrefix 是 magpie 命名密钥的前缀（internal/access/access.go 的 Prefix）。
const generatedKeyPrefix = "sk-magpie-key-"

// newGatewayKey 生成一把新的网关密钥，形式与 magpie 自己生成的一致。
func newGatewayKey() string {
	return generatedKeyPrefix + randomHex(24)
}

// validGatewayKey 按 magpie 对「自定义密钥」的要求做基本校验
// （internal/access/access.go 的 ownSecret：8-256 个可打印 ASCII，无空格）。
func validGatewayKey(key string) error {
	if len(key) < 8 || len(key) > 256 {
		return errors.New("密钥长度要在 8-256 个字符之间")
	}
	for i := 0; i < len(key); i++ {
		if c := key[i]; c <= ' ' || c > '~' {
			return errors.New("密钥只能包含字母、数字和英文符号，不能有空格")
		}
	}
	return nil
}

// ensureGatewayKey 保证配置里有一把密钥，并把它写进 magpie 的 caller-keys.json。
// 返回最终使用的密钥；写文件失败时也返回密钥（至少能带上试试）。
func ensureGatewayKey(store *ConfigStore) (string, error) {
	cfg := store.Get()
	key := strings.TrimSpace(cfg.MagpieGatewayKey)
	if key == "" {
		key = newGatewayKey()
		updated, err := store.Update(func(c *Config) error {
			c.MagpieGatewayKey = key
			return nil
		})
		if err != nil {
			return key, err
		}
		cfg = updated
		logInfo("已生成 magpie 网关密钥：%s…（自动保存，无需手动填写）", key[:16])
	}
	return key, writeCallerKey(cfg.MagpieDataDir, key)
}

// handleGatewayKeyRegenerate 换一把新密钥：写进 caller-keys.json、存进配置，
// 并把上一把自动生成的密钥从 magpie 的密钥表里删掉（否则会越攒越多）。
func (s *server) handleGatewayKeyRegenerate(w http.ResponseWriter, r *http.Request) {
	old := strings.TrimSpace(s.store.Get().MagpieGatewayKey)
	key := newGatewayKey()
	cfg, err := s.store.Update(func(c *Config) error {
		c.MagpieGatewayKey = key
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	if old != "" && old != key {
		if err := removeCallerKey(cfg.MagpieDataDir, old); err != nil {
			logWarn("清理旧网关密钥失败：%v", err)
		}
	}
	if err := writeCallerKey(cfg.MagpieDataDir, key); err != nil {
		logWarn("写入 magpie 网关密钥失败：%v", err)
	}
	logInfo("已重新生成 magpie 网关密钥：%s…", key[:16])
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "magpieGatewayKey": key})
}

// handleGatewayKeyShow 返回当前密钥，前端用来在设置页展示（免去手动复制粘贴）。
func (s *server) handleGatewayKeyShow(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.Get()
	key := strings.TrimSpace(cfg.MagpieGatewayKey)
	written := false
	if key != "" {
		written = callerKeyExists(cfg.MagpieDataDir, key)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"magpieGatewayKey": key,
		// inMagpie 表示这把密钥确实在 magpie 的 caller-keys.json 里：
		// false 时说明数据目录不对（多半是容器部署），需要用户手动粘贴一把。
		"inMagpie": written,
	})
}

// writeCallerKey 把 secret 写进 <dataDir>/caller-keys.json。
// 已存在且未被 off 关闭时什么都不做；被 off 关闭时把 off 去掉（控制台要用它）。
func writeCallerKey(dataDir, secret string) error {
	secret = strings.TrimSpace(secret)
	if dataDir == "" || secret == "" {
		return nil
	}
	path := filepath.Join(dataDir, "caller-keys.json")
	raws, err := readCallerKeys(path)
	if err != nil {
		return err
	}

	found := false
	changed := false
	out := make([]json.RawMessage, 0, len(raws)+1)
	for _, raw := range raws {
		var k struct {
			Secret string `json:"secret"`
			Off    bool   `json:"off"`
		}
		_ = json.Unmarshal(raw, &k)
		if k.Secret != secret {
			out = append(out, raw)
			continue
		}
		found = true
		if k.Off {
			// 用户在 magpie 网页里把这把密钥关了。控制台要读状态，必须让它开着。
			var m map[string]json.RawMessage
			if json.Unmarshal(raw, &m) == nil {
				delete(m, "off")
				if nb, err := json.Marshal(m); err == nil {
					raw = nb
					changed = true
				}
			}
		}
		out = append(out, raw)
	}
	if !found {
		entry, err := json.Marshal(map[string]any{
			"id":     randomHex(12),
			"name":   "鹊桥",
			"secret": secret,
		})
		if err != nil {
			return err
		}
		out = append(out, entry)
		changed = true
	}
	if !changed {
		return nil
	}
	return saveCallerKeys(path, out)
}

// removeCallerKey 从 caller-keys.json 里删掉指定密钥（换新密钥时清理旧的）。
func removeCallerKey(dataDir, secret string) error {
	secret = strings.TrimSpace(secret)
	if dataDir == "" || secret == "" {
		return nil
	}
	path := filepath.Join(dataDir, "caller-keys.json")
	raws, err := readCallerKeys(path)
	if err != nil {
		return err
	}
	out := make([]json.RawMessage, 0, len(raws))
	removed := false
	for _, raw := range raws {
		var k struct {
			Secret string `json:"secret"`
		}
		_ = json.Unmarshal(raw, &k)
		if k.Secret == secret {
			removed = true
			continue
		}
		out = append(out, raw)
	}
	if !removed {
		return nil
	}
	return saveCallerKeys(path, out)
}

// callerKeyExists 判断密钥是否在 caller-keys.json 里（设置页展示用）。
func callerKeyExists(dataDir, secret string) bool {
	if dataDir == "" || secret == "" {
		return false
	}
	raws, err := readCallerKeys(filepath.Join(dataDir, "caller-keys.json"))
	if err != nil {
		return false
	}
	for _, raw := range raws {
		var k struct {
			Secret string `json:"secret"`
			Off    bool   `json:"off"`
		}
		if json.Unmarshal(raw, &k) == nil && k.Secret == secret && !k.Off {
			return true
		}
	}
	return false
}

// readCallerKeys 读 caller-keys.json；文件不存在按空表处理（magpie 自己也这样）。
func readCallerKeys(path string) ([]json.RawMessage, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	var raws []json.RawMessage
	if err := json.Unmarshal(b, &raws); err != nil {
		return nil, fmt.Errorf("caller-keys.json 解析失败：%w", err)
	}
	return raws, nil
}

// saveCallerKeys 原子写入，格式与权限都对齐 magpie 自己的 save()：
// MarshalIndent 两空格缩进、末尾换行、0600。
func saveCallerKeys(path string, raws []json.RawMessage) error {
	if raws == nil {
		raws = []json.RawMessage{}
	}
	b, err := json.MarshalIndent(raws, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".bridge-tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(path, 0o600)
}
