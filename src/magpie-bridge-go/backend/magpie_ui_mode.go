package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// errNoMagpieWeb 表示这份 magpie 根本没有开启网页界面。
var errNoMagpieWeb = errors.New("magpie 没有开启网页界面")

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
// Agents 与 Library 的子页，用户会以为「Linux 版功能少了」。
//
// 写形态有两条路，优先走第一条：
//
//  1. 直接改 magpie 数据目录里的 settings.json。实测 magpie 运行中会监听这个
//     文件（fsnotify），外部写入 1.2 秒内就重新判定并刷新 bootPrefs，效果与调
//     接口完全一致。这条路不需要任何鉴权，所以即使 magpie 不是控制台拉起的
//     （拿不到它的网页密钥）也能生效 —— NAS 上「设了完整模式却没生效」正是
//     因为旧实现只会走接口、而接口在没有网页密钥时必然 401。
//
//  2. 兜底：调 magpie 网页端的 POST /api/settings/gateway-mode。这个接口属于
//     magpie 的网页服务（--addr 那个端口），不是网关 /v1/*，要走网页端口 +
//     magpie_web_<网页端口> cookie，值就是 MAGPIE_WEB_KEY（控制台自己拉起
//     magpie 时会注入 cfg.MagpieKey）。只有第 1 条路写不进去时才走它。
//
// 注意 gatewayMode 的取值是字符串，"" 表示「让 magpie 自己判断」，此时要把
// 这个键删掉而不是写空串（magpie 用 omitempty 序列化，空串等价于不存在）。

// gatewayModePath 是 magpie 网页端设置界面形态的接口。
const gatewayModePath = "/api/settings/gateway-mode"

// applyGatewayMode 把形态写进 magpie 的设置。mode 取 "on"/"off"/""。
//
// 先直接改数据目录里的 settings.json；那条路失败（目录不可写、文件不存在等）
// 再退回网页接口。
func applyGatewayMode(cfg Config, mode string) error {
	fileErr := writeGatewayModeFile(cfg, mode)
	if fileErr == nil {
		return nil
	}
	if err := postGatewayMode(cfg, mode); err != nil {
		// 两条都失败时把两条原因都报出来，省得只看到「401」却不知道文件为什么没写。
		return fmt.Errorf("写 settings.json 失败：%v；调接口也失败：%w", fileErr, err)
	}
	return nil
}

// writeGatewayModeFile 直接改 magpie 数据目录里的 settings.json。
//
// 只动 gatewayMode 这一个键，其它字段原样保留（settings.json 里还有几十个
// magpie 自己的设置，不能重建成结构体再写回，否则会丢字段）。
func writeGatewayModeFile(cfg Config, mode string) error {
	dir := strings.TrimSpace(cfg.MagpieDataDir)
	if dir == "" {
		return fmt.Errorf("没有配置 magpie 数据目录")
	}
	path := filepath.Join(dir, "settings.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	settings := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return fmt.Errorf("settings.json 格式不对：%w", err)
		}
	}
	// 认一下这是不是 magpie 的设置文件：magpie 的 settings.json 一定有 lang / theme
	// 这类键。如果用户把「数据目录」指到了别处（magpie 实际不读这个文件），
	// 写进去只会造成「日志说成功、界面没变化」的假象 —— 宁可报错走接口兜底。
	if !looksLikeMagpieSettings(settings) {
		return fmt.Errorf("%s 不像 magpie 的 settings.json", path)
	}

	if mode == "" {
		// 自动：删掉这个键，让 magpie 自己判断。
		if _, ok := settings["gatewayMode"]; !ok {
			return nil
		}
		delete(settings, "gatewayMode")
	} else {
		encoded, err := json.Marshal(mode)
		if err != nil {
			return err
		}
		settings["gatewayMode"] = encoded
	}

	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')

	// 先写临时文件再改名：magpie 正在监听这个文件，读到写了一半的内容会报错。
	tmp := path + ".bridge-tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// looksLikeMagpieSettings 判断这份 JSON 是不是 magpie 的 settings.json。
// 判据用 magpie 一定有的键（lang / theme / textSize 之类），避免误写别的文件。
func looksLikeMagpieSettings(settings map[string]json.RawMessage) bool {
	if len(settings) == 0 {
		return false
	}
	for _, k := range []string{"lang", "theme", "textSize", "currency", "tray"} {
		if _, ok := settings[k]; ok {
			return true
		}
	}
	return false
}

// postGatewayMode 是兜底路径：调 magpie 网页端的接口。
func postGatewayMode(cfg Config, mode string) error {
	ep := cfg.webEndpoint()
	if !ep.ok() {
		return errNoMagpieWeb
	}
	body, err := json.Marshal(map[string]string{"mode": mode})
	if err != nil {
		return err
	}
	target := "http://127.0.0.1:" + strconv.Itoa(ep.Port) + gatewayModePath
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if ep.Key != "" {
		req.Header.Set("Cookie", magpieWebCookieName(ep.Port)+"="+ep.Key)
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
