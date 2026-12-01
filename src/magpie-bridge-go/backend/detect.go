package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 这里集中放「magpie 装在哪、数据在哪、日志在哪」的探测逻辑。
// 探测顺序按可控性从高到低：环境变量 → 常见安装位置 → PATH 查找。
// 所有函数都不 panic、找不到就返回空串，由上层决定如何提示。
//
// 只考虑飞牛 OS（Linux）。曾经的 Windows / macOS 分支已经删掉：控制台是飞牛
// 的 FPK 应用，只会在 Linux 上跑，留着别的平台候选只会让代码看起来「跨平台」，
// 实际上没人验证过。

// detectMagpieBin 找 magpie 可执行文件。
func detectMagpieBin() string {
	if v := strings.TrimSpace(os.Getenv("MAGPIE_BIN")); v != "" {
		return v
	}
	candidates := []string{
		"/usr/local/bin/magpie",
		"/usr/bin/magpie",
		"/opt/magpie/magpie",
		"/opt/magpie/bin/magpie",
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", "magpie"),
			filepath.Join(home, "bin", "magpie"),
		)
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	if p, err := lookPathAny("magpie"); err == nil {
		return p
	}
	return ""
}

// detectMagpieDataDir 找 magpie 的数据目录。
//
// magpie 用 os.UserConfigDir() 定位自己的数据目录（<配置目录>/magpie）：Linux 上是
// $XDG_CONFIG_HOME 或 ~/.config。它**没有** MAGPIE_CONFIG 这个变量（曾经以为有，
// 实测被静默忽略，magpie 照旧读写默认目录），所以这里只在环境里显式给了
// MAGPIE_CONFIG 时兼容性地认它。
//
// 飞牛上 magpie 有可能是平台或另一个用户起的（控制台以 root 跑在 FPK 里），
// 那种情况下 ~/.config/magpie 是 root 的目录、里面什么都没有。所以最后会扫一遍
// /home/*/.config/magpie 找真正有数据的那个 —— 常见的是 magpie 装在普通用户下。
func detectMagpieDataDir() string {
	if v := strings.TrimSpace(os.Getenv("MAGPIE_CONFIG")); v != "" {
		return v
	}
	candidates := make([]string, 0, 8)
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		candidates = append(candidates, filepath.Join(xdg, "magpie"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".config", "magpie"))
	}
	candidates = append(candidates, "/root/.config/magpie")

	// 优先返回「已经存在且看起来像数据目录」的那个。
	for _, c := range candidates {
		if looksLikeMagpieData(c) {
			return c
		}
	}
	// 再看别的用户家目录（最多扫 20 个，避免在奇怪的环境里卡住）。
	if hits, err := filepath.Glob("/home/*/.config/magpie"); err == nil {
		for i, c := range hits {
			if i >= 20 {
				break
			}
			if looksLikeMagpieData(c) {
				return c
			}
		}
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			return c
		}
	}
	return candidates[0]
}

func looksLikeMagpieData(dir string) bool {
	// usage.jsonl 也作为判定依据：有些部署里 settings.json 在别处，但调用日志就在这个目录。
	for _, name := range []string{"settings.json", "providers.json", "gateway.json", "usage.jsonl"} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

// detectMagpieLogFile 找 magpie 的应用日志。
// 按「候选 + 存在性」挑第一个；Linux 上 magpie 把日志放在 state 目录。
func detectMagpieLogFile(dataDir string) string {
	if v := strings.TrimSpace(os.Getenv("MAGPIE_LOG")); v != "" {
		return v
	}
	candidates := []string{}
	if dataDir != "" {
		candidates = append(candidates,
			filepath.Join(dataDir, "logs", "app.log"),
			filepath.Join(dataDir, "app.log"),
		)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		candidates = append(candidates, filepath.Join(xdg, "magpie", "logs", "app.log"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(home, ".local", "state", "magpie", "logs", "app.log"),
			filepath.Join(home, ".local", "share", "magpie", "logs", "app.log"),
		)
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

// lookPathAny 是 exec.LookPath 的薄包装，单独抽出来是为了在测试里替换。
var lookPathAny = func(name string) (string, error) {
	return execLookPath(name)
}

func execLookPath(name string) (string, error) {
	pathEnv := os.Getenv("PATH")
	sep := string(os.PathListSeparator)
	for _, dir := range strings.Split(pathEnv, sep) {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s 不在 PATH 中", name)
}
