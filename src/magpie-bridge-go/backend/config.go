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
	"strconv"
	"strings"
	"sync"
	"time"
)

const configVersion = 3

// defaultMagpiePort 是 magpie 网关的默认端口。
const defaultMagpiePort = 3425

// magpie 网页界面的三种形态，见 Config.MagpieUIMode。
const (
	uiModeFull    = "full"
	uiModeGateway = "gateway"
	uiModeAuto    = "auto"
)

// defaultMagpieUIMode 默认走完整模式：NAS 上一般没装 agent，magpie 会自动进网关
// 模式，界面比 Windows 少掉 Agents 与 Library 的子页，看起来像「功能缺失」。
const defaultMagpieUIMode = uiModeFull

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
	//
	// 只存端口，不存完整地址：控制台和 magpie 永远在同一台机器上，地址一定是
	// 回环；把地址拆成「主机 + 端口」两个输入框只会让用户改了一个、另一个忘改，
	// 然后概览页一直显示「已停止」。
	//
	// 端口是「网关」端口（agents 连的那个 /v1/* 服务）。magpie 的网页界面是
	// 另一个端口（见 magpieWebPort），控制台只把它反代到 /magpie/ 子路径，
	// 不暴露给用户。
	MagpiePort int    `json:"magpiePort"` // 网关端口，默认 3425
	MagpieKey  string `json:"magpieKey"`  // 自动生成：只作 magpie 网页的 MAGPIE_WEB_KEY，网关回环免密不需要它
	MagpieBin  string `json:"magpieBin"`  // magpie 可执行文件路径

	// MagpieWebPort 是 magpie 网页界面的端口，0 表示自动发现。
	//
	// magpie 自己拉起（magpie web）时默认听 3430，app 的「浏览器访问」看
	// web-page.json，装了系统服务看服务单元里的 --web=；控制台自己拉起时用
	// 「网关端口 + 1」。所以这个端口不能写死，见 magpie_web.go 的发现逻辑；
	// 只有自动发现不灵（比如容器把网页端口映射到别处）时才让用户手动指定。
	MagpieWebPort int `json:"magpieWebPort"`
	// MagpieDisabled 表示用户点了「停用」：控制台不使用任何版本，
	// 也不会在启动时自动探测补上 MagpieBin。
	MagpieDisabled bool   `json:"magpieDisabled"`
	MagpieDataDir  string `json:"magpieDataDir"`
	MagpieLogFile  string `json:"magpieLogFile"`

	// MagpieGatewayKey 是用户手填的 magpie 网关密钥（Authorization: Bearer）。
	//
	// 平时用不着：控制台从回环连 magpie，回环免密。但飞牛 NAS 上 magpie 常跑在
	// 容器里，容器看到的源地址是网桥而不是回环，magpie 就把控制台当远端，要求
	// 带一个 enabled 的网关密钥，否则 401（文档 docs/reference.md 的 Docker 段）。
	// 这种部署下宿主机往往看不到容器的数据目录，自动读 lanKey / caller-keys.json
	// 都不成立，只能让用户从 magpie 网页「Gateway › Gateway keys」生成一把填进来。
	//
	// 留空表示不用密钥：仍然先试数据目录里的 lanKey、再试 caller-keys.json。
	MagpieGatewayKey string `json:"magpieGatewayKey"`

	// MagpieUIMode 决定 magpie 网页界面的形态（不是控制台自己的界面）：
	//   "full"    完整模式，Agents / Library 全都在（默认）
	//   "gateway" 网关模式，只有网关相关的页，没有 Agents 标签
	//   "auto"    由 magpie 自己判断：magpie web --gateway，或本机没装任何 agent 时进网关模式
	//
	// 这个值不通过环境变量传（magpie 没有对应 env），而是拉起 magpie 之后调它的
	// POST /api/settings/gateway-mode 写进 magpie 自己的设置里。默认给 full，是因为
	// NAS 上通常没装 agent，magpie 会自动进网关模式，用户看到的界面比 Windows 少一半。
	MagpieUIMode string `json:"magpieUiMode"`

	// 目录
	BackupDir string     `json:"backupDir"`
	ExtraDirs []ExtraDir `json:"extraDirs"`

	// 更新与网络
	UpdateCheck  bool   `json:"updateCheck"`
	GithubMirror string `json:"githubMirror"` // 空 = 直连；否则形如 https://ghfast.top/

	// HttpProxy 是「鹊桥自己」出站用的代理：下载 magpie 版本、查 GitHub release、
	// 检查更新都走它。空 = 直连（沿用系统环境变量里的代理）。
	HttpProxy string `json:"httpProxy"`

	// MagpieProxy 是「magpie 进程」出站用的代理，与 HttpProxy 互不影响。
	// magpie 自己认 HTTP_PROXY / HTTPS_PROXY（Go 的 ProxyFromEnvironment），
	// 所以控制台拉起它时把这两个变量注入进子进程环境即可。
	//
	// 拆成两个而不是共用一个：NAS 上常见「只有 magpie 需要走代理去连上游 API，
	// 鹊桥自己下版本走直连更快」，反之亦然。共用会逼用户二选一。
	MagpieProxy string `json:"magpieProxy"`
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
		MagpiePort:    defaultMagpiePort,
		UpdateCheck:   true,
	}
	cfg.applyDefaults()
	return cfg
}

// magpieXDGDir 返回要注入给 magpie 的 XDG_CONFIG_HOME，空表示不注入。
//
// magpie 用 os.UserConfigDir() 定位自己的数据目录，也就是 <XDG_CONFIG_HOME>/magpie；
// 它没有 MAGPIE_CONFIG 这类「直接指定数据目录」的变量（实测 MAGPIE_CONFIG 被静默
// 忽略）。所以只有当配置里的数据目录本身就是「…/magpie」这种布局时，才能用 XDG
// 把它钉死；换成别的目录名，magpie 仍然会用自己的默认目录。
func (c Config) magpieXDGDir() string {
	dir := strings.TrimRight(strings.TrimSpace(c.MagpieDataDir), `/\`)
	if dir == "" || !strings.EqualFold(filepath.Base(dir), "magpie") {
		return ""
	}
	return filepath.Dir(dir)
}

// magpieAddr 是 magpie 网关的监听地址，永远是本机回环。
// 回环网关免密：magpie 对 127.0.0.1 上的请求不要求密钥，所以控制台访问它
// 时不带 Authorization 头（带一个错的 key 反而会被判 401）。
func (c Config) magpieAddr() string {
	return "127.0.0.1:" + strconv.Itoa(c.magpiePort())
}

// magpieURL 是控制台访问 magpie 网关 API 用的基址。
func (c Config) magpieURL() string {
	return "http://" + c.magpieAddr()
}

// magpieWebPort 是控制台自己拉起 magpie 时指定的网页端口。
//
// magpie web 是双端口：--addr 是网页 UI，MAGPIE_ADDR 是网关。两者不能相同
// （实测同端口会 502）。控制台把网页反代到 /magpie/ 子路径，这个端口对用户
// 不可见，固定取「网关端口 + 1」。
//
// 注意这只是「我们启动时用的端口」，不等于「反代该连的端口」：magpie 也可能
// 由 app / 系统服务启动，端口在别处。反代目标一律走 webEndpoint()（见
// magpie_web.go）。
func (c Config) magpieWebPort() int {
	return c.magpiePort() + 1
}

// magpieWebAddr 是控制台拉起 magpie 时网页界面的监听地址。
func (c Config) magpieWebAddr() string {
	return "127.0.0.1:" + strconv.Itoa(c.magpieWebPort())
}

// magpieArgs 由端口推导启动参数：--addr 指向网页端口，网关端口由 MAGPIE_ADDR
// 环境变量指定（见 magpie_manager.go 的 magpieEnv）。用户改端口后点启动，
// 两个端口都会跟着变 —— 这是之前把 --addr 硬编码在可编辑参数里的直接后果。
//
// 用户在设置里指定了网页端口时用它；否则用「网关端口 + 1」。
func (c Config) magpieArgs() []string {
	addr := c.magpieWebAddr()
	if c.MagpieWebPort > 0 && c.MagpieWebPort <= 65535 {
		addr = "127.0.0.1:" + strconv.Itoa(c.MagpieWebPort)
	}
	return []string{"web", "--no-open", "--addr", addr}
}

func (c Config) magpiePort() int {
	if c.MagpiePort <= 0 || c.MagpiePort > 65535 {
		return defaultMagpiePort
	}
	return c.MagpiePort
}

// magpieUIMode 返回规范化的界面形态，非法值一律回落默认的完整模式。
func (c Config) magpieUIMode() string {
	switch c.MagpieUIMode {
	case uiModeFull, uiModeGateway, uiModeAuto:
		return c.MagpieUIMode
	default:
		return defaultMagpieUIMode
	}
}

// gatewayModeSetting 把界面形态翻译成 magpie 的 gatewayMode 取值：
// "off" 完整、 "on" 网关、 "" 自动。
func (c Config) gatewayModeSetting() string {
	switch c.magpieUIMode() {
	case uiModeGateway:
		return "on"
	case uiModeAuto:
		return ""
	default:
		return "off"
	}
}

// applyDefaults 补齐空字段。老配置升级后新增的字段走这里，不需要迁移脚本。
func (c *Config) applyDefaults() {
	if c.ConfigVersion != configVersion {
		c.ConfigVersion = configVersion
	}
	if c.MagpiePort <= 0 || c.MagpiePort > 65535 {
		c.MagpiePort = defaultMagpiePort
	}
	if c.MagpieKey == "" {
		// 自动生成一个：它只作 magpie 网页界面的 MAGPIE_WEB_KEY，让「第二个图标」
		// 打开 magpie 网页时不用再让用户去别处复制密钥。网关本身在回环上是免密的。
		c.MagpieKey = randomHex(20)
	}
	if c.MagpieBin == "" && !c.MagpieDisabled {
		c.MagpieBin = detectMagpieBin()
	}
	if c.MagpieDataDir == "" {
		c.MagpieDataDir = detectMagpieDataDir()
	}
	if c.MagpieLogFile == "" {
		c.MagpieLogFile = detectMagpieLogFile(c.MagpieDataDir)
	}
	if c.MagpieGatewayKey == "" {
		// 控制台自己的网关密钥：启动 magpie 前写进它的 caller-keys.json，
		// 这样读状态不用用户手工生成、复制、粘贴（见 magpie_key.go）。
		c.MagpieGatewayKey = newGatewayKey()
	}
	if c.magpieUIMode() != c.MagpieUIMode {
		// 空值或非法值（老配置升级上来是空串）统一写成默认的完整模式。
		c.MagpieUIMode = defaultMagpieUIMode
	}
	if c.BackupDir == "" {
		c.BackupDir = filepath.Join(filepath.Dir(c.MagpieDataDir), "magpie-bridge-backups")
	}
	if c.ExtraDirs == nil {
		c.ExtraDirs = []ExtraDir{}
	}
	c.GithubMirror = normalizeMirror(c.GithubMirror)
	c.HttpProxy = strings.TrimSpace(c.HttpProxy)
	c.MagpieProxy = strings.TrimSpace(c.MagpieProxy)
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

// normalizeProxy 校验并规范化代理地址：空表示直连，非空必须带协议头。
// 只接受 http/https/socks5 —— Go 的 http.Transport 只支持这三种。
func normalizeProxy(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "socks5://") {
		return "", errors.New("代理地址必须以 http://、https:// 或 socks5:// 开头")
	}
	return s, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(time.Now().String())))
	}
	return hex.EncodeToString(b)
}
