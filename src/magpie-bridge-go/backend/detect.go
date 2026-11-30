package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// 这里集中放「magpie 装在哪、数据在哪、日志在哪」的探测逻辑。
// 探测顺序按可控性从高到低：环境变量 → 常见安装位置 → PATH 查找。
// 所有函数都不 panic、找不到就返回空串，由上层决定如何提示。

// detectMagpieBin 找 magpie 可执行文件。
func detectMagpieBin() string {
	if v := strings.TrimSpace(os.Getenv("MAGPIE_BIN")); v != "" {
		return v
	}
	exe := "magpie"
	if runtime.GOOS == "windows" {
		exe = "magpie.exe"
	}
	candidates := []string{}
	if runtime.GOOS == "windows" {
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			candidates = append(candidates, filepath.Join(pf, "magpie", exe))
		}
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			candidates = append(candidates,
				filepath.Join(la, "Programs", "magpie", exe),
				filepath.Join(la, "magpie", exe),
			)
		}
	} else {
		candidates = append(candidates,
			"/usr/local/bin/magpie",
			"/usr/bin/magpie",
			"/opt/magpie/magpie",
		)
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates,
				filepath.Join(home, ".local", "bin", "magpie"),
				filepath.Join(home, "bin", "magpie"),
			)
		}
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	if p, err := lookPathAny(exe); err == nil {
		return p
	}
	return ""
}

// detectMagpieDataDir 找 magpie 的数据目录。
//
// magpie 用 os.UserConfigDir() 定位自己的数据目录（<配置目录>/magpie）：Linux 与
// macOS 上是 $XDG_CONFIG_HOME 或 ~/.config，Windows 上是 %APPDATA%。它**没有**
// MAGPIE_CONFIG 这个变量（曾经以为有，实测被静默忽略，magpie 照旧读写默认目录），
// 所以这里只在环境里显式给了 MAGPIE_CONFIG 时兼容性地认它，其余按 magpie 自己
// 的规则推。
func detectMagpieDataDir() string {
	if v := strings.TrimSpace(os.Getenv("MAGPIE_CONFIG")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	candidates := make([]string, 0, 4)
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		candidates = append(candidates, filepath.Join(xdg, "magpie"))
	}
	candidates = append(candidates, filepath.Join(home, ".config", "magpie"))
	if runtime.GOOS == "windows" {
		if ad := os.Getenv("APPDATA"); ad != "" {
			candidates = append(candidates, filepath.Join(ad, "magpie"))
		}
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			candidates = append(candidates, filepath.Join(la, "magpie"))
		}
	}
	// 优先返回「已经存在且看起来像数据目录」的那个（含 settings.json 或 providers.json）。
	for _, c := range candidates {
		if looksLikeMagpieData(c) {
			return c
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
// 各平台位置不同，且 desktop / CLI 版本不一致，所以按「候选 + 存在性」挑第一个。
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
	if runtime.GOOS == "windows" {
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			candidates = append(candidates,
				filepath.Join(la, "magpie", "logs", "app.log"),
				filepath.Join(la, "magpie", "app.log"),
			)
		}
	} else if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates,
				filepath.Join(home, "Library", "Logs", "magpie", "app.log"),
				filepath.Join(home, "Library", "Application Support", "magpie", "logs", "app.log"),
			)
		}
	} else {
		if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
			candidates = append(candidates, filepath.Join(xdg, "magpie", "logs", "app.log"))
		}
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates,
				filepath.Join(home, ".local", "state", "magpie", "logs", "app.log"),
				filepath.Join(home, ".local", "share", "magpie", "logs", "app.log"),
			)
		}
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
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".cmd", ".bat", ""}
	}
	for _, dir := range strings.Split(pathEnv, sep) {
		if dir == "" {
			continue
		}
		for _, ext := range exts {
			p := filepath.Join(dir, name+ext)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("%s 不在 PATH 中", name)
}
