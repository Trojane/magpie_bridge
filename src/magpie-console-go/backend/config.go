package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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

const configVersion = 1

// 首次安装的默认控制台密码。与参考实现一致：可直接用，装完在「概览 → 连接信息」里能看到，
// 也可以在「设置 → 安全」里改。
const defaultPassword = "magpie-console"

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
type Config struct {
	ConfigVersion int    `json:"configVersion"`
	Password      string `json:"password"`      // pbkdf2$iter$salt$hash
	SessionSecret string `json:"sessionSecret"` // 会话 cookie 的 HMAC 密钥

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

	UpdateCheck bool `json:"updateCheck"`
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
		Password:      hashPassword(defaultPassword),
		SessionSecret: randomHex(32),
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
	if c.ConfigVersion == 0 {
		c.ConfigVersion = configVersion
	}
	if c.SessionSecret == "" {
		c.SessionSecret = randomHex(32)
	}
	if c.Password == "" {
		c.Password = hashPassword(defaultPassword)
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
}

// ---------- 口令哈希（PBKDF2-HMAC-SHA256，标准库实现，无外部依赖） ----------

const pbkdf2Iter = 120000

func hashPassword(pw string) string {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		// 熵源不可用时退化为固定盐：仍能启动，安全性下降但不会白屏。
		copy(salt, []byte("magpie-console!!"))
	}
	key := pbkdf2Key([]byte(pw), salt, pbkdf2Iter, 32)
	return fmt.Sprintf("pbkdf2$%d$%s$%s", pbkdf2Iter, hex.EncodeToString(salt), hex.EncodeToString(key))
}

func verifyPassword(pw, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2" {
		return false
	}
	var iter int
	if _, err := fmt.Sscanf(parts[1], "%d", &iter); err != nil || iter <= 0 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil {
		return false
	}
	got := pbkdf2Key([]byte(pw), salt, iter, len(want))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func pbkdf2Key(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	hLen := prf.Size()
	blocks := (keyLen + hLen - 1) / hLen
	dk := make([]byte, 0, blocks*hLen)
	var idx [4]byte
	u := make([]byte, hLen)
	for block := 1; block <= blocks; block++ {
		prf.Reset()
		prf.Write(salt)
		idx[0] = byte(block >> 24)
		idx[1] = byte(block >> 16)
		idx[2] = byte(block >> 8)
		idx[3] = byte(block)
		prf.Write(idx[:])
		dk = prf.Sum(dk)
		t := dk[len(dk)-hLen:]
		copy(u, t)
		for n := 2; n <= iter; n++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for i := range u {
				t[i] ^= u[i]
			}
		}
	}
	return dk[:keyLen]
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(time.Now().String())))
	}
	return hex.EncodeToString(b)
}
