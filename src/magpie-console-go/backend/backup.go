package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 备份 = 把 magpie 数据目录打成 tar.gz 放到备份目录。
// 用 tar.gz 而不是 zip：飞牛是 Linux，tar.gz 保留权限位，且流式读写内存占用稳定。

type BackupFile struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	SizeBytes int64     `json:"sizeBytes"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *server) handleBackups(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.Get()
	// 备份目录是控制台自己推导出来的，第一次打开目录页时顺手建好，
	// 免得页面上一直挂着一个「目录不存在」的红标。
	if cfg.BackupDir != "" {
		if fi, err := os.Stat(cfg.BackupDir); err != nil || !fi.IsDir() {
			_ = os.MkdirAll(cfg.BackupDir, 0o755)
		}
	}
	files, err := listBackups(cfg.BackupDir)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"data": []BackupFile{}, "dir": cfg.BackupDir, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": files, "dir": cfg.BackupDir})
}

func listBackups(dir string) ([]BackupFile, error) {
	if dir == "" {
		return nil, fmt.Errorf("未配置备份目录")
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupFile{}, nil
		}
		return nil, err
	}
	out := []BackupFile{}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".tar.gz") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupFile{
			Name:      e.Name(),
			Path:      filepath.Join(dir, e.Name()),
			SizeBytes: fi.Size(),
			CreatedAt: fi.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *server) handleBackupCreate(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.Get()
	if cfg.MagpieDataDir == "" {
		writeErr(w, http.StatusBadRequest, "未配置 magpie 数据目录")
		return
	}
	if fi, err := os.Stat(cfg.MagpieDataDir); err != nil || !fi.IsDir() {
		writeErr(w, http.StatusBadRequest, "magpie 数据目录不存在："+cfg.MagpieDataDir)
		return
	}
	if err := os.MkdirAll(cfg.BackupDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "无法创建备份目录："+err.Error())
		return
	}
	name := "magpie-backup-" + time.Now().Format("20060102-150405") + ".tar.gz"
	dst := filepath.Join(cfg.BackupDir, name)

	logInfo("开始备份 %s → %s", cfg.MagpieDataDir, dst)
	n, err := writeTarGz(cfg.MagpieDataDir, dst)
	if err != nil {
		logError("备份失败：%v", err)
		os.Remove(dst)
		writeErr(w, http.StatusInternalServerError, "备份失败："+err.Error())
		return
	}
	logInfo("备份完成：%s（%d 个文件，%s）", name, n, humanBytes(fileSize(dst)))
	writeJSON(w, http.StatusOK, BackupFile{
		Name: name, Path: dst, SizeBytes: fileSize(dst), CreatedAt: time.Now(),
	})
}

func fileSize(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return 0
}

// writeTarGz 递归打包 srcDir 到 dst，返回写入的文件数。
// 跳过备份目录自身（避免把备份装进备份）与 plugins/node_modules 这类可重建的大目录。
func writeTarGz(srcDir, dst string) (int, error) {
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()

	gz := gzip.NewWriter(out)
	gz.Name = filepath.Base(dst)
	tw := tar.NewWriter(gz)

	srcAbs, _ := filepath.Abs(srcDir)
	dstAbs, _ := filepath.Abs(dst)
	count := 0

	err = filepath.Walk(srcAbs, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return nil // 单个文件读不到就跳过，不中断整个备份
		}
		abs, _ := filepath.Abs(path)
		if abs == dstAbs {
			return nil
		}
		// 不备份可重建的依赖目录
		if info.IsDir() {
			base := info.Name()
			if base == "node_modules" || base == "mcp-npm" || base == ".git" {
				return filepath.SkipDir
			}
		}
		rel, err := filepath.Rel(srcAbs, abs)
		if err != nil || rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)

		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return nil
		}
		hdr.Name = rel
		if info.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(abs)
			if err != nil {
				return nil
			}
			_, err = io.Copy(tw, f)
			f.Close()
			if err != nil {
				return err
			}
			count++
		}
		return nil
	})
	if err != nil {
		tw.Close()
		gz.Close()
		return count, err
	}
	if err := tw.Close(); err != nil {
		return count, err
	}
	return count, gz.Close()
}

func (s *server) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		writeErr(w, http.StatusBadRequest, "备份文件名不合法")
		return
	}
	cfg := s.store.Get()
	p := filepath.Join(cfg.BackupDir, name)
	if err := os.Remove(p); err != nil {
		writeErr(w, http.StatusNotFound, "删除失败："+err.Error())
		return
	}
	logInfo("已删除备份：%s", name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if body.Name == "" || strings.ContainsAny(body.Name, `/\`) || strings.Contains(body.Name, "..") {
		writeErr(w, http.StatusBadRequest, "备份文件名不合法")
		return
	}
	cfg := s.store.Get()
	archive := filepath.Join(cfg.BackupDir, body.Name)
	if fi, err := os.Stat(archive); err != nil || fi.IsDir() {
		writeErr(w, http.StatusNotFound, "备份文件不存在")
		return
	}
	if cfg.MagpieDataDir == "" {
		writeErr(w, http.StatusBadRequest, "未配置 magpie 数据目录")
		return
	}
	logInfo("开始恢复备份 %s → %s", body.Name, cfg.MagpieDataDir)
	// 恢复前先给当前数据做一份「恢复前快照」，避免误操作不可逆。
	if err := os.MkdirAll(cfg.BackupDir, 0o755); err == nil {
		pre := filepath.Join(cfg.BackupDir, "before-restore-"+time.Now().Format("20060102-150405")+".tar.gz")
		if _, err := writeTarGz(cfg.MagpieDataDir, pre); err == nil {
			logInfo("已保存恢复前快照：%s", filepath.Base(pre))
		}
	}
	n, err := extractTarGz(archive, cfg.MagpieDataDir)
	if err != nil {
		logError("恢复失败：%v", err)
		writeErr(w, http.StatusInternalServerError, "恢复失败："+err.Error())
		return
	}
	logInfo("恢复完成：%d 个文件。请重启 magpie 使数据生效。", n)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "files": n, "needRestart": true})
}

// extractTarGz 解包到 dstDir，拒绝路径穿越（../）。
func extractTarGz(archive, dstDir string) (int, error) {
	f, err := os.Open(archive)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	dstAbs, _ := filepath.Abs(dstDir)
	if err := os.MkdirAll(dstAbs, 0o755); err != nil {
		return 0, err
	}
	count := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return count, err
		}
		name := filepath.ToSlash(hdr.Name)
		target := filepath.Join(dstAbs, filepath.FromSlash(name))
		abs, _ := filepath.Abs(target)
		if abs != dstAbs && !strings.HasPrefix(abs, dstAbs+string(os.PathSeparator)) {
			return count, fmt.Errorf("备份中包含非法路径：%s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(abs, 0o755)
		case tar.TypeReg:
			os.MkdirAll(filepath.Dir(abs), 0o755)
			out, err := os.OpenFile(abs, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				return count, err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return count, err
			}
			out.Close()
			count++
		}
	}
	return count, nil
}

// ---------- GitHub release 检查 ----------

const releaseRepo = "yetone/magpie-releases"

// fetchLatestRelease 查 GitHub 最新 release，与本地 magpie 版本比较。
// 用 api.github.com（公开仓库无需 token），失败时返回带 Error 的对象而不是 500 ——
// 「检查更新失败」不该让概览页报错。
// 访问走「设置 → 更新与网络」里的加速源与代理：直连不通时再套加速源试一次。
func fetchLatestRelease(ctx context.Context, cfg Config) *UpdateInfo {
	info := &UpdateInfo{Current: currentMagpieVersion(), CheckedAt: time.Now()}
	apiURL := "https://api.github.com/repos/" + releaseRepo + "/releases/latest"
	urls := []string{apiURL}
	if cfg.GithubMirror != "" {
		urls = append(urls, mirrorURL(cfg.GithubMirror, apiURL))
	}
	client := httpClientFor(cfg, 15*time.Second)

	var lastErr error
	for _, u := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "magpie-console/"+consoleVersion)
		resp, err := client.Do(req)
		if err != nil {
			lastErr = errors.New("无法连接 GitHub：" + err.Error())
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("GitHub 返回 %d", resp.StatusCode)
			continue
		}
		if readErr != nil {
			lastErr = readErr
			continue
		}
		var rel struct {
			TagName     string    `json:"tag_name"`
			HTMLURL     string    `json:"html_url"`
			Body        string    `json:"body"`
			PublishedAt time.Time `json:"published_at"`
			Draft       bool      `json:"draft"`
			Prerelease  bool      `json:"prerelease"`
		}
		if err := json.Unmarshal(body, &rel); err != nil {
			lastErr = errors.New("解析 GitHub 返回失败")
			continue
		}
		latest := strings.TrimPrefix(rel.TagName, "v")
		info.Latest = latest
		info.URL = rel.HTMLURL
		info.Published = rel.PublishedAt
		info.Notes = truncate(rel.Body, 4000)
		info.HasUpdate = compareVersions(latest, info.Current) > 0
		return info
	}
	if lastErr != nil {
		info.Error = lastErr.Error()
	}
	return info
}

// currentMagpieVersion 优先问运行中的 magpie，其次读数据目录的 last-version 文件。
func currentMagpieVersion() string {
	if magpieMgr != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if info, err := magpieMgr.client.Info(ctx); err == nil && info.Version != "" {
			return info.Version
		}
	}
	return ""
}

// compareVersions 比较 a.b.c 形式的版本号，返回 -1/0/1。
// 段数不同时短的补 0（0.1.5 == 0.1.5.0）。
func compareVersions(a, b string) int {
	pa := versionParts(a)
	pb := versionParts(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionParts(v string) []int {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if v == "" {
		return nil
	}
	// 去掉 -beta / +build 之类的后缀
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	segs := strings.Split(v, ".")
	out := make([]int, 0, len(segs))
	for _, s := range segs {
		n := 0
		for _, r := range s {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
		}
		out = append(out, n)
	}
	return out
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
