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
	"sync"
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

// 备份文件名前缀。只有这两个前缀的文件才是鹊桥自己写出来的备份 ——
// 备份目录常常是用户自己选的公共目录（比如 /vol1/1000/workspace），
// 里面可能还放着别的应用（OpenCode 控制台等）的备份，不能一起列出来，
// 更不能让用户把它们当成 magpie 的数据恢复进来。
const (
	backupPrefix  = "magpie-backup-"
	restorePrefix = "before-restore-"
)

func isMagpieBackupName(name string) bool {
	if !strings.HasSuffix(name, ".tar.gz") {
		return false
	}
	return strings.HasPrefix(name, backupPrefix) || strings.HasPrefix(name, restorePrefix)
}

// uniqueBackupName 在 dir 里找一个不冲突的文件名。
// 备份名精确到秒，连续点两次「备份」会落在同一秒；不避开就会把上一份覆盖掉。
func uniqueBackupName(dir, name string) string {
	if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
		return name
	}
	base := strings.TrimSuffix(name, ".tar.gz")
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d.tar.gz", base, i)
		if _, err := os.Stat(filepath.Join(dir, cand)); os.IsNotExist(err) {
			return cand
		}
	}
	return fmt.Sprintf("%s-%d.tar.gz", base, time.Now().UnixNano())
}

// hasBackupContent 判断数据目录里有没有真的可备份的文件。
// magpie 没装或从没启动过时，数据目录要么不存在，要么是个空壳；
// 这时打出来的 tar.gz 只有几十字节，恢复它反而会把现有数据清掉。
func hasBackupContent(dir string) bool {
	found := false
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			if skipBackupDir(info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if info.Mode().IsRegular() {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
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
		if e.IsDir() || !isMagpieBackupName(e.Name()) {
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

// ---------- 备份任务（异步 + 进度 + 取消） ----------
//
// 备份/恢复都可能是几百 MB、几十万文件的活，同步阻塞会让浏览器一直转圈，
// 用户也没法取消。这里改成和版本下载一样的模式：接口立刻返回 202，
// 真正的工作在 goroutine 里跑，前端轮询 /api/backups/status 拿进度。

type backupJob struct {
	mu         sync.Mutex
	running    bool
	kind       string // backup | restore
	phase      string // scanning | writing | extracting | done | error | cancelled
	name       string // 备份文件名
	bytes      int64  // 已处理字节
	totalBytes int64  // 预计总字节（0 = 未知）
	files      int    // 已处理文件数
	errMsg     string
	cancel     context.CancelFunc
}

type BackupStatus struct {
	Running    bool   `json:"running"`
	Kind       string `json:"kind"`
	Phase      string `json:"phase"`
	Name       string `json:"name"`
	Bytes      int64  `json:"bytes"`
	TotalBytes int64  `json:"totalBytes"`
	Files      int    `json:"files"`
	Error      string `json:"error,omitempty"`
}

func (s *server) backupStatus() BackupStatus {
	j := s.backup
	j.mu.Lock()
	defer j.mu.Unlock()
	return BackupStatus{
		Running:    j.running,
		Kind:       j.kind,
		Phase:      j.phase,
		Name:       j.name,
		Bytes:      j.bytes,
		TotalBytes: j.totalBytes,
		Files:      j.files,
		Error:      j.errMsg,
	}
}

func (s *server) handleBackupStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.backupStatus())
}

// handleBackupCancel 取消正在进行的备份或恢复。
func (s *server) handleBackupCancel(w http.ResponseWriter, r *http.Request) {
	j := s.backup
	j.mu.Lock()
	if !j.running {
		j.mu.Unlock()
		writeErr(w, http.StatusConflict, "当前没有正在进行的备份或恢复")
		return
	}
	cancel := j.cancel
	kind := j.kind
	// 先落状态，避免取消生效前 goroutine 把状态改成 done。
	// running 同时落回 false：请求已经中断，不落的话前端会一直转圈、
	// 再点一次取消还会返回 200。
	j.phase = "cancelled"
	j.errMsg = ""
	j.running = false
	j.cancel = nil
	j.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	logInfo("已取消%s", kindLabel(kind))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func kindLabel(kind string) string {
	if kind == "restore" {
		return "恢复"
	}
	return "备份"
}

// setBackupPhase 更新阶段；被取消后不再接受 done/extracting 之类的后续阶段。
func (s *server) setBackupPhase(phase, errMsg string) {
	j := s.backup
	j.mu.Lock()
	if j.phase == "cancelled" && phase != "error" && phase != "cancelled" {
		j.mu.Unlock()
		return
	}
	j.phase = phase
	if errMsg != "" {
		j.errMsg = errMsg
	}
	if phase == "done" || phase == "error" || phase == "cancelled" {
		j.running = false
		j.cancel = nil
	}
	j.mu.Unlock()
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
	if !hasBackupContent(cfg.MagpieDataDir) {
		writeErr(w, http.StatusBadRequest, "magpie 的数据目录还是空的（"+cfg.MagpieDataDir+"），没有可备份的内容。先安装并启动 magpie，等它写入配置后再备份。")
		return
	}
	if err := os.MkdirAll(cfg.BackupDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "无法创建备份目录："+err.Error())
		return
	}

	name := uniqueBackupName(cfg.BackupDir, backupPrefix+time.Now().Format("20060102-150405")+".tar.gz")

	j := s.backup
	j.mu.Lock()
	if j.running {
		cur := j.kind
		j.mu.Unlock()
		writeErr(w, http.StatusConflict, "正在"+kindLabel(cur)+"，请等它完成或先取消")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.running = true
	j.kind = "backup"
	j.phase = "scanning"
	j.name = name
	j.bytes = 0
	j.totalBytes = 0
	j.files = 0
	j.errMsg = ""
	j.cancel = cancel
	j.mu.Unlock()

	logInfo("开始备份 %s → %s", cfg.MagpieDataDir, name)
	go s.runBackup(ctx, cfg, name)

	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "name": name})
}

func (s *server) runBackup(ctx context.Context, cfg Config, name string) {
	dst := filepath.Join(cfg.BackupDir, name)
	total := scanTreeSize(cfg.MagpieDataDir)
	s.backup.mu.Lock()
	s.backup.totalBytes = total
	s.backup.mu.Unlock()

	s.setBackupPhase("writing", "")
	n, err := writeTarGzCtx(ctx, cfg.MagpieDataDir, dst, func(written int64, files int) {
		s.backup.mu.Lock()
		s.backup.bytes = written
		s.backup.files = files
		s.backup.mu.Unlock()
	})
	if err != nil {
		os.Remove(dst)
		if ctx.Err() != nil {
			logInfo("备份已取消：%s", name)
			return
		}
		logError("备份失败：%v", err)
		s.setBackupPhase("error", "备份失败："+err.Error())
		return
	}
	logInfo("备份完成：%s（%d 个文件，%s）", name, n, humanBytes(fileSize(dst)))
	s.setBackupPhase("done", "")
}

func (s *server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if body.Name == "" || strings.ContainsAny(body.Name, `/\`) || strings.Contains(body.Name, "..") || !isMagpieBackupName(body.Name) {
		writeErr(w, http.StatusBadRequest, "备份文件名不合法：只接受鹊桥生成的 magpie-backup-*.tar.gz 与 before-restore-*.tar.gz")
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

	j := s.backup
	j.mu.Lock()
	if j.running {
		cur := j.kind
		j.mu.Unlock()
		writeErr(w, http.StatusConflict, "正在"+kindLabel(cur)+"，请等它完成或先取消")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.running = true
	j.kind = "restore"
	j.phase = "scanning"
	j.name = body.Name
	j.bytes = 0
	j.totalBytes = 0
	j.files = 0
	j.errMsg = ""
	j.cancel = cancel
	j.mu.Unlock()

	logInfo("开始恢复备份 %s → %s", body.Name, cfg.MagpieDataDir)
	go s.runRestore(ctx, cfg, body.Name, archive)

	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "name": body.Name})
}

func (s *server) runRestore(ctx context.Context, cfg Config, name, archive string) {
	s.backup.mu.Lock()
	s.backup.totalBytes = fileSize(archive)
	s.backup.mu.Unlock()

	// 恢复前先给当前数据做一份「恢复前快照」，避免误操作不可逆。
	// 快照本身也是一次完整备份，进度照样要报，否则用户会以为卡住了。
	if err := os.MkdirAll(cfg.BackupDir, 0o755); err == nil {
		pre := filepath.Join(cfg.BackupDir, uniqueBackupName(cfg.BackupDir, restorePrefix+time.Now().Format("20060102-150405")+".tar.gz"))
		s.setBackupPhase("writing", "")
		if _, err := writeTarGzCtx(ctx, cfg.MagpieDataDir, pre, func(written int64, files int) {
			s.backup.mu.Lock()
			s.backup.bytes = written
			s.backup.files = files
			s.backup.mu.Unlock()
		}); err != nil {
			os.Remove(pre)
			if ctx.Err() != nil {
				logInfo("恢复已取消（快照阶段）：%s", name)
				return
			}
			logWarn("恢复前快照失败（继续恢复）：%v", err)
		} else {
			logInfo("已保存恢复前快照：%s", filepath.Base(pre))
		}
	}
	if ctx.Err() != nil {
		return
	}

	s.backup.mu.Lock()
	s.backup.bytes = 0
	s.backup.totalBytes = fileSize(archive)
	s.backup.files = 0
	s.backup.mu.Unlock()
	s.setBackupPhase("extracting", "")
	n, err := extractTarGzCtx(ctx, archive, cfg.MagpieDataDir, func(written int64, files int) {
		s.backup.mu.Lock()
		s.backup.bytes = written
		s.backup.files = files
		s.backup.mu.Unlock()
	})
	if err != nil {
		if ctx.Err() != nil {
			logInfo("恢复已取消：%s", name)
			return
		}
		logError("恢复失败：%v", err)
		s.setBackupPhase("error", "恢复失败："+err.Error())
		return
	}
	logInfo("恢复完成：%d 个文件。请重启 magpie 使数据生效。", n)
	s.setBackupPhase("done", "")
}

// scanTreeSize 预估要打包的总字节数，只为了给进度条一个分母。
// 单个文件读不到就跳过，不影响后续真正打包。
func scanTreeSize(srcDir string) int64 {
	var total int64
	_ = filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			base := info.Name()
			if base == "node_modules" || base == "mcp-npm" || base == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// skipBackupDir 是打包时跳过的可重建目录。
func skipBackupDir(name string) bool {
	return name == "node_modules" || name == "mcp-npm" || name == ".git"
}

func fileSize(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return 0
}

// writeTarGzCtx 递归打包 srcDir 到 dst，返回写入的文件数。
// 跳过备份目录自身（避免把备份装进备份）与 plugins/node_modules 这类可重建的大目录。
// ctx 取消时立即返回 ctx.Err()，调用方负责删掉半成品文件。
func writeTarGzCtx(ctx context.Context, srcDir, dst string, progress func(written int64, files int)) (int, error) {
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
	var written int64

	err = filepath.Walk(srcAbs, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return nil // 单个文件读不到就跳过，不中断整个备份
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		abs, _ := filepath.Abs(path)
		if abs == dstAbs {
			return nil
		}
		// 不备份可重建的依赖目录
		if info.IsDir() {
			if skipBackupDir(info.Name()) {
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
			n, err := io.Copy(tw, f)
			f.Close()
			if err != nil {
				return err
			}
			written += n
			count++
			if progress != nil {
				progress(written, count)
			}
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
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") || !isMagpieBackupName(name) {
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

// extractTarGzCtx 解包到 dstDir，拒绝路径穿越（../），ctx 取消时立即返回。
func extractTarGzCtx(ctx context.Context, archive, dstDir string, progress func(written int64, files int)) (int, error) {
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
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return count, err
		}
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
			n, err := io.Copy(out, tr)
			out.Close()
			if err != nil {
				return count, err
			}
			written += n
			count++
			if progress != nil {
				progress(written, count)
			}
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
		req.Header.Set("User-Agent", "magpie-bridge/"+consoleVersion)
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
