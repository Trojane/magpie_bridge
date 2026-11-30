package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------- 概览 ----------

// OverviewPayload 是概览页首屏需要的全部数据，一次请求拿齐，减少往返。
type OverviewPayload struct {
	Status    MagpieStatus `json:"status"`
	Usage     *Usage       `json:"usage"`
	Quotas    []Quota      `json:"quotas"`
	Requests  []RequestRow `json:"requests"`
	Visitors  []Visitor    `json:"visitors"`
	Settings  PublicSettings `json:"settings"`
	Update    *UpdateInfo  `json:"update"`
}

func (s *server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := s.mgr.Status(ctx)

	payload := OverviewPayload{
		Status:   st,
		Visitors: visitors.listAll(clientIP(r)),
		Settings: s.publicSettings(),
		Quotas:   []Quota{},
		Requests: []RequestRow{},
	}

	if st.Running {
		// 三个接口并行取，任何一个失败都不影响其它模块。
		type res struct {
			usage    *Usage
			quotas   []Quota
			requests []RequestRow
		}
		ch := make(chan res, 1)
		go func() {
			var out res
			c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if u, err := s.client.Usage(c, "30d"); err == nil {
				out.usage = u
			}
			if q, err := s.client.Quotas(c); err == nil {
				out.quotas = q
			}
			if rows, err := s.client.Requests(c, 12); err == nil {
				out.requests = rows
			}
			ch <- out
		}()
		select {
		case got := <-ch:
			payload.Usage = got.usage
			if got.quotas != nil {
				payload.Quotas = got.quotas
			}
			if got.requests != nil {
				payload.Requests = got.requests
			}
		case <-time.After(16 * time.Second):
			logWarn("概览数据采集超时，先返回状态")
		}
	}

	if cfg := s.store.Get(); cfg.UpdateCheck {
		if u := cachedUpdate(); u != nil {
			payload.Update = u
		}
	}

	writeJSON(w, http.StatusOK, payload)
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.Status(r.Context()))
}

// handleStatusStream 每 2 秒推一次状态；进程启停事件立即推。
func (s *server) handleStatusStream(w http.ResponseWriter, r *http.Request) {
	sse, ok := newSSE(w)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "当前连接不支持流式推送")
		return
	}
	notify, unsub := s.mgr.subscribe()
	defer unsub()

	ctx := r.Context()
	send := func() bool {
		return sse.event("status", s.mgr.Status(ctx)) == nil
	}
	if !send() {
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-notify:
			if !send() {
				return
			}
		case <-ticker.C:
			if !send() {
				return
			}
		case <-heartbeat.C:
			sse.comment("ping")
		}
	}
}

func (s *server) handleMagpieStart(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Start(); err != nil {
		logError("启动 magpie 失败：%v", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	go func() {
		if !s.mgr.waitReady(90 * time.Second) {
			logWarn("magpie 启动后 90 秒内仍不可用")
		}
		s.mgr.notify()
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleMagpieStop(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Stop(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleMagpieRestart(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Restart(); err != nil {
		logError("重启 magpie 失败：%v", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	go func() {
		if !s.mgr.waitReady(90 * time.Second) {
			logWarn("magpie 重启后 90 秒内仍不可用")
		}
		s.mgr.notify()
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- 访问列表 ----------

func (s *server) handleVisitors(w http.ResponseWriter, r *http.Request) {
	list := visitors.listAll(clientIP(r))
	for i := range list {
		list[i].UserAgent = uaLabel(list[i].UserAgent)
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": list})
}

func (s *server) handleVisitorDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !visitors.remove(id) {
		writeErr(w, http.StatusNotFound, "记录不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleVisitorsStream(w http.ResponseWriter, r *http.Request) {
	sse, ok := newSSE(w)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "当前连接不支持流式推送")
		return
	}
	notify, unsub := visitors.subscribe()
	defer unsub()

	ip := clientIP(r)
	payload := func() []Visitor {
		list := visitors.listAll(ip)
		for i := range list {
			list[i].UserAgent = uaLabel(list[i].UserAgent)
		}
		return list
	}
	if sse.event("visitors", map[string]any{"data": payload()}) != nil {
		return
	}
	ctx := r.Context()
	// 访问者的「最近访问时间」在每次 API 请求时都会变，但 touch 不再推事件
	// （否则会与前端重新拉取列表形成死循环）。所以这里定时补推一次，
	// 让页面上的时间保持在十几秒内，而不是只在有人新登录时才刷新。
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-notify:
			if sse.event("visitors", map[string]any{"data": payload()}) != nil {
				return
			}
		case <-tick.C:
			if sse.event("visitors", map[string]any{"data": payload()}) != nil {
				return
			}
		}
	}
}

// ---------- 日志 ----------

const logSnapshotMax = 500 * 1024

func (s *server) handleLogs(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"content":   logs.snapshot(logSnapshotMax),
		"consoleLog": filepath.Join(s.store.Dir(), "console.log"),
		"magpieLog": cfg.MagpieLogFile,
	})
}

func (s *server) handleLogsStream(w http.ResponseWriter, r *http.Request) {
	sse, ok := newSSE(w)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "当前连接不支持流式推送")
		return
	}
	notify, unsub := logs.subscribe()
	defer unsub()

	// 首帧推完整快照，前端直接替换内容（重连后也能自愈）。
	cfg := s.store.Get()
	if sse.event("log", map[string]any{
		"content":    logs.snapshot(logSnapshotMax),
		"consoleLog": filepath.Join(s.store.Dir(), "console.log"),
		"magpieLog":  cfg.MagpieLogFile,
	}) != nil {
		return
	}

	ctx := r.Context()
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-notify:
			// 合并突发：等 150ms 把这一批日志攒完再推，避免每行一次 SSE。
			time.Sleep(150 * time.Millisecond)
			if sse.event("log", map[string]any{"content": logs.snapshot(logSnapshotMax)}) != nil {
				return
			}
		case <-heartbeat.C:
			sse.comment("ping")
		}
	}
}

func (s *server) handleLogsDownload(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.Get()
	name := "magpie-console-" + time.Now().Format("20060102-150405") + ".log"
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	var b strings.Builder
	if cfg.MagpieLogFile != "" {
		fmt.Fprintf(&b, "===== console =====\n")
	}
	b.WriteString(logs.snapshot(0))
	if cfg.MagpieLogFile != "" {
		if f, err := os.Open(cfg.MagpieLogFile); err == nil {
			defer f.Close()
			fmt.Fprintf(&b, "\n===== magpie (%s) =====\n", cfg.MagpieLogFile)
			// 只取最后 2MB，避免下载一个几百 MB 的文件。
			if fi, err := f.Stat(); err == nil && fi.Size() > 2<<20 {
				f.Seek(fi.Size()-(2<<20), io.SeekStart)
			}
			io.Copy(&b, io.LimitReader(f, 2<<20))
		}
	}
	io.WriteString(w, b.String())
}

// ---------- 用量 / 配额 / 账号 / 模型 ----------

func (s *server) handleUsage(w http.ResponseWriter, r *http.Request) {
	period := r.URL.Query().Get("period")
	u, err := s.client.Usage(r.Context(), period)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *server) handleUsageRequests(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rows, err := s.client.Requests(r.Context(), limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func (s *server) handleQuotas(w http.ResponseWriter, r *http.Request) {
	q, err := s.client.Quotas(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": q})
}

func (s *server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	a, err := s.client.Accounts(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": a})
}

func (s *server) handleModels(w http.ResponseWriter, r *http.Request) {
	m, err := s.client.Models(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": m, "count": len(m)})
}

// ---------- 设置 ----------

// PublicSettings 是能安全下发给前端的配置（不含口令哈希、会话密钥）。
type PublicSettings struct {
	MagpieURL     string     `json:"magpieUrl"`
	MagpieKey     string     `json:"magpieKey"`
	MagpieBin     string     `json:"magpieBin"`
	MagpieDataDir string     `json:"magpieDataDir"`
	MagpieLogFile string     `json:"magpieLogFile"`
	MagpieArgs    []string   `json:"magpieArgs"`
	ManageMagpie  bool       `json:"manageMagpie"`
	BackupDir     string     `json:"backupDir"`
	WorkspaceDir  string     `json:"workspaceDir"`
	ExtraDirs     []ExtraDir `json:"extraDirs"`
	UpdateCheck   bool       `json:"updateCheck"`
	ConsoleVersion string    `json:"consoleVersion"`
	DataDir       string     `json:"dataDir"`
}

func (s *server) publicSettings() PublicSettings {
	cfg := s.store.Get()
	return PublicSettings{
		MagpieURL:      cfg.MagpieURL,
		MagpieKey:      cfg.MagpieKey,
		MagpieBin:      cfg.MagpieBin,
		MagpieDataDir:  cfg.MagpieDataDir,
		MagpieLogFile:  cfg.MagpieLogFile,
		MagpieArgs:     cfg.MagpieArgs,
		ManageMagpie:   cfg.ManageMagpie,
		BackupDir:      cfg.BackupDir,
		WorkspaceDir:   cfg.WorkspaceDir,
		ExtraDirs:      cfg.ExtraDirs,
		UpdateCheck:    cfg.UpdateCheck,
		ConsoleVersion: consoleVersion,
		DataDir:        s.store.Dir(),
	}
}

func (s *server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.publicSettings())
}

func (s *server) handleSettingsPut(w http.ResponseWriter, r *http.Request) {
	var body PublicSettings
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确："+err.Error())
		return
	}
	if body.MagpieURL != "" && !strings.HasPrefix(body.MagpieURL, "http") {
		writeErr(w, http.StatusBadRequest, "magpie 地址必须以 http:// 或 https:// 开头")
		return
	}
	oldCfg := s.store.Get()
	_, err := s.store.Update(func(c *Config) error {
		c.MagpieURL = strings.TrimRight(strings.TrimSpace(body.MagpieURL), "/")
		c.MagpieKey = strings.TrimSpace(body.MagpieKey)
		c.MagpieBin = expandPath(body.MagpieBin)
		c.MagpieDataDir = expandPath(body.MagpieDataDir)
		c.MagpieLogFile = expandPath(body.MagpieLogFile)
		if len(body.MagpieArgs) > 0 {
			c.MagpieArgs = body.MagpieArgs
		}
		c.ManageMagpie = body.ManageMagpie
		if d := expandPath(body.BackupDir); d != "" {
			c.BackupDir = d
		}
		c.WorkspaceDir = expandPath(body.WorkspaceDir)
		c.UpdateCheck = body.UpdateCheck
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	// 备份目录换了就把旧备份搬过去：用户改目录的本意是「以后都存这儿」，
	// 不是「把之前的历史丢掉」。
	if newDir := s.store.Get().BackupDir; newDir != "" && newDir != oldCfg.BackupDir {
		if moved, failed := migrateBackups(oldCfg.BackupDir, newDir); moved > 0 || failed > 0 {
			logInfo("备份目录已迁移：%d 个文件搬到了 %s（失败 %d 个）", moved, newDir, failed)
		}
	}
	logInfo("设置已更新")
	writeJSON(w, http.StatusOK, s.publicSettings())
}

// migrateBackups 把旧备份目录里的 .tar.gz 搬到新目录，返回成功与失败数量。
func migrateBackups(oldDir, newDir string) (moved, failed int) {
	if oldDir == "" || newDir == "" {
		return 0, 0
	}
	oldAbs, _ := filepath.Abs(oldDir)
	newAbs, _ := filepath.Abs(newDir)
	if oldAbs == newAbs {
		return 0, 0
	}
	files, err := listBackups(oldAbs)
	if err != nil || len(files) == 0 {
		return 0, 0
	}
	if err := os.MkdirAll(newAbs, 0o755); err != nil {
		return 0, len(files)
	}
	for _, f := range files {
		dst := filepath.Join(newAbs, f.Name)
		// 新目录里已有同名文件就不覆盖（多半是同一次备份的副本）
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := os.Rename(filepath.Join(oldAbs, f.Name), dst); err != nil {
			failed++
			continue
		}
		moved++
	}
	return moved, failed
}

func (s *server) handlePasswordChange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	cfg := s.store.Get()
	if !verifyPassword(body.Old, cfg.Password) {
		writeErr(w, http.StatusForbidden, "当前密码不正确")
		return
	}
	if len(body.New) < 6 {
		writeErr(w, http.StatusBadRequest, "新密码至少 6 位")
		return
	}
	if _, err := s.store.Update(func(c *Config) error {
		c.Password = hashPassword(body.New)
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	logInfo("控制台密码已修改")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- 目录 ----------

type DirEntry struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	Label     string    `json:"label,omitempty"`
	Kind      string    `json:"kind"` // magpie-data | backup | workspace | extra
	Exists    bool      `json:"exists"`
	SizeBytes int64     `json:"sizeBytes"`
	Entries   int       `json:"entries"`
	AddedAt   time.Time `json:"addedAt,omitempty"`
	ReadOnly  bool      `json:"readOnly"`
}

func (s *server) handleDirectories(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.Get()
	var out []DirEntry

	add := func(id, path, label, kind string, ro bool) {
		if strings.TrimSpace(path) == "" {
			return
		}
		e := DirEntry{ID: id, Path: path, Label: label, Kind: kind, ReadOnly: ro}
		if fi, err := os.Stat(path); err == nil && fi.IsDir() {
			e.Exists = true
			e.SizeBytes, e.Entries = dirSize(path, 1)
		}
		out = append(out, e)
	}

	add("magpie-data", cfg.MagpieDataDir, "magpie 数据目录", "magpie-data", false)
	// 备份目录是控制台自己推导出来的，不存在就顺手建好，避免页面上挂着无意义的红标
	if cfg.BackupDir != "" {
		if fi, err := os.Stat(cfg.BackupDir); err != nil || !fi.IsDir() {
			_ = os.MkdirAll(cfg.BackupDir, 0o755)
		}
	}
	add("backup", cfg.BackupDir, "备份目录", "backup", false)
	add("workspace", cfg.WorkspaceDir, "工作目录", "workspace", false)
	for _, d := range cfg.ExtraDirs {
		add(d.ID, d.Path, d.Label, "extra", false)
	}
	if out == nil {
		out = []DirEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (s *server) handleDirectoryAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path  string `json:"path"`
		Label string `json:"label"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	p := expandPath(body.Path)
	if p == "" {
		writeErr(w, http.StatusBadRequest, "请填写目录路径")
		return
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		writeErr(w, http.StatusBadRequest, "目录不存在或不可访问："+p)
		return
	}
	var added ExtraDir
	if _, err := s.store.Update(func(c *Config) error {
		for _, d := range c.ExtraDirs {
			if d.Path == p {
				return errors.New("该目录已经添加过了")
			}
		}
		added = ExtraDir{ID: randomHex(6), Path: p, Label: body.Label, AddedAt: time.Now()}
		c.ExtraDirs = append(c.ExtraDirs, added)
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	logInfo("已添加目录：%s", p)
	writeJSON(w, http.StatusOK, added)
}

func (s *server) handleDirectoryRemove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.Update(func(c *Config) error {
		for i := range c.ExtraDirs {
			if c.ExtraDirs[i].ID == id {
				removed := c.ExtraDirs[i].Path
				c.ExtraDirs = append(c.ExtraDirs[:i], c.ExtraDirs[i+1:]...)
				logInfo("已移除目录：%s", removed)
				return nil
			}
		}
		return errors.New("目录不存在")
	}); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleWorkspaceSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	p := expandPath(body.Path)
	if p != "" {
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			writeErr(w, http.StatusBadRequest, "目录不存在或不可访问："+p)
			return
		}
	}
	if _, err := s.store.Update(func(c *Config) error {
		c.WorkspaceDir = p
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	logInfo("工作目录已设为：%s", p)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "workspaceDir": p})
}

// dirSize 统计目录大小与文件数。depth 限制递归深度（1 = 只看直接子项的文件）。
func dirSize(path string, depth int) (bytes int64, entries int) {
	ents, err := os.ReadDir(path)
	if err != nil {
		return 0, 0
	}
	for _, e := range ents {
		entries++
		full := filepath.Join(path, e.Name())
		if e.IsDir() {
			if depth > 1 {
				b, n := dirSize(full, depth-1)
				bytes += b
				entries += n
			}
			continue
		}
		if fi, err := e.Info(); err == nil {
			bytes += fi.Size()
		}
	}
	return bytes, entries
}

// ---------- 更新检查 ----------

type UpdateInfo struct {
	Current   string    `json:"current"`
	Latest    string    `json:"latest"`
	HasUpdate bool      `json:"hasUpdate"`
	URL       string    `json:"url"`
	Published time.Time `json:"published"`
	Notes     string    `json:"notes"`
	CheckedAt time.Time `json:"checkedAt"`
	Error     string    `json:"error,omitempty"`
}

var (
	updateCache   *UpdateInfo
	updateCacheAt time.Time
)

func cachedUpdate() *UpdateInfo {
	if updateCache == nil {
		return nil
	}
	if time.Since(updateCacheAt) > 10*time.Minute {
		return updateCache // 过期也先用着，后台会刷新
	}
	return updateCache
}

func (s *server) handleUpdateInfo(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("refresh") != "" {
		info := fetchLatestRelease(r.Context())
		updateCache = info
		updateCacheAt = time.Now()
		writeJSON(w, http.StatusOK, info)
		return
	}
	if u := cachedUpdate(); u != nil {
		writeJSON(w, http.StatusOK, u)
		return
	}
	info := fetchLatestRelease(r.Context())
	updateCache = info
	updateCacheAt = time.Now()
	writeJSON(w, http.StatusOK, info)
}

// refreshUpdateCache 后台定时刷新，让概览页打开即有数据。
func refreshUpdateCache() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info := fetchLatestRelease(ctx)
	updateCache = info
	updateCacheAt = time.Now()
}

func sortedDirs(list []string) []string {
	out := append([]string(nil), list...)
	sort.Strings(out)
	return out
}
