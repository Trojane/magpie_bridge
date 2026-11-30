package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const configVersion = 2

// ExtraDir 是用户在「目录」页手动添加的目录（用于备份与快捷打开）。
type ExtraDir struct {
	ID      string    `json:"id"`
	Path    string    `json:"path"`
	Label   string    `json:"label,omitempty"`
	AddedAt time.Time `json:"addedAt"`
}

// Config 是控制台自己的配置，落在 var/config.json。
// 注意：这里不保存 magpie 的密钥池、账号等业务数据 —— 那些由 magpie 自己管，
// 控制台只是通过 HTTP 读它、通过命令行/进程控制它。
//
// 控制台没有自己的登录口令：它由飞牛的统一网关鉴权，直接访问只监听本机。
type Config struct {
	ConfigVersion int `json:"configVersion"`

	// magpie 网关
	MagpieURL     string   `json:"magpieUrl"`     // 默认 http://127.0.0.1:3425
	MagpieKey     string   `json:"magpieKey"`     // 可选：MAGPIE_WEB_KEY / gateway key
	MagpieBin     string   `json:"magpieBin"`     // magpie 可执行文件路径
	MagpieDataDir string   `json:"magpieDataDir"` // MAGPIE_CONFIG
	MagpieLogFile string   `json:"magpieLogFile"`
	MagpieArgs    []string `json:"magpieArgs"` // 启动参数，默认 web --no-open --addr 127.0.0.1:3425
	ManageMagpie  bool     `json:"manageMagpie"`

	// 目录
	BackupDir    string     `json:"backupDir"`
	ExtraDirs    []ExtraDir `json:"extraDirs"`
	WorkspaceDir string     `json:"workspaceDir"`

	// 更新与网络
	UpdateCheck  bool   `json:"updateCheck"`
	GithubMirror string `json:"githubMirror"` // 空 = 直连；否则形如 https://ghfast.top/
	HttpProxy    string `json:"httpProxy"`    // 空 = 直连；http:// 或 socks5://
}

// ConfigStore 提供带锁的配置读写。
type ConfigStore struct {
	mu   sync.RWMutex
	cfg  *Config
	path string
	dir  string
}

func NewConfigStore(dir string) (*ConfigStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &ConfigStore{dir: dir, path: filepath.Join(dir, "config.json")}
	cfg, err := loadConfig(s.path)
	if err != nil {
		return nil, err
	}
	s.cfg = cfg
	return s, nil
}

func (s *ConfigStore) Dir() string { return s.dir }

func (s *ConfigStore) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return *s.cfg
}

// Update 在锁内改配置并落盘。mutate 返回 error 时不写盘。
func (s *ConfigStore) Update(mutate func(*Config) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := *s.cfg
	if err := mutate(&next); err != nil {
		return *s.cfg, err
	}
	if err := saveConfig(s.path, &next); err != nil {
		return *s.cfg, err
	}
	s.cfg = &next
	return next, nil
}

func loadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		cfg := defaultConfig()
		if err := saveConfig(path, cfg); err != nil {
			return nil, err
		}
		return cfg, nil
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("config.json 解析失败: %w", err)
	}
	cfg.applyDefaults()
	return &cfg, nil
}

func saveConfig(path string, cfg *Config) error {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func defaultConfig() *Config {
	cfg := &Config{
		ConfigVersion: configVersion,
		MagpieURL:     "http://127.0.0.1:3425",
		MagpieArgs:    []string{"web", "--no-open", "--addr", "127.0.0.1:3425"},
		ManageMagpie:  true,
		UpdateCheck:   true,
	}
	cfg.applyDefaults()
	return cfg
}

// applyDefaults 补齐空字段。老配置升级后新增的字段走这里，不需要迁移脚本。
func (c *Config) applyDefaults() {
	if c.ConfigVersion != configVersion {
		c.ConfigVersion = configVersion
	}
	if c.MagpieURL == "" {
		c.MagpieURL = "http://127.0.0.1:3425"
	}
	c.MagpieURL = strings.TrimRight(c.MagpieURL, "/")
	if len(c.MagpieArgs) == 0 {
		c.MagpieArgs = []string{"web", "--no-open", "--addr", "127.0.0.1:3425"}
	}
	if c.MagpieBin == "" {
		c.MagpieBin = detectMagpieBin()
	}
	if c.MagpieDataDir == "" {
		c.MagpieDataDir = detectMagpieDataDir()
	}
	if c.MagpieLogFile == "" {
		c.MagpieLogFile = detectMagpieLogFile(c.MagpieDataDir)
	}
	if c.BackupDir == "" {
		c.BackupDir = filepath.Join(filepath.Dir(c.MagpieDataDir), "magpie-console-backups")
	}
	if c.ExtraDirs == nil {
		c.ExtraDirs = []ExtraDir{}
	}
	c.GithubMirror = normalizeMirror(c.GithubMirror)
	c.HttpProxy = strings.TrimSpace(c.HttpProxy)
}

// normalizeMirror 把用户填的加速源统一成「前缀 + 原始 URL」的形式。
// 常见的公共加速源都是这种用法：https://ghfast.top/ + https://github.com/...
func normalizeMirror(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "https://" + s
	}
	if !strings.HasSuffix(s, "/") {
		s += "/"
	}
	return s
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(time.Now().String())))
	}
	return hex.EncodeToString(b)
}
