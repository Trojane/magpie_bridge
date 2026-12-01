package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// magpie 版本管理：把官方 release 的二进制下到控制台自己的数据目录，
// 按版本并列安装，切换时只改配置里的 MagpieBin（必要时重启 magpie）。
//
// 为什么不让用户自己放二进制：飞牛的包目录升级时会被整体替换，
// 放在 var 下才不会丢；而且版本列表、校验、切换可以一次做完。

const (
	releasesPerPage = 20
	githubRepoAPI   = "https://api.github.com/repos/" + releaseRepo + "/releases"
	githubDownload  = "https://github.com/" + releaseRepo + "/releases/download"
)

// VersionEntry 是本地已安装的一个版本。
type VersionEntry struct {
	Version     string    `json:"version"`
	Path        string    `json:"path"`
	SizeBytes   int64     `json:"sizeBytes"`
	InstalledAt time.Time `json:"installedAt"`
	Active      bool      `json:"active"`
}

// RemoteVersion 是 GitHub 上的一个可选版本。
type RemoteVersion struct {
	Version   string    `json:"version"`
	Published time.Time `json:"published"`
	Asset     string    `json:"asset"`
	SizeBytes int64     `json:"sizeBytes"`
	Installed bool      `json:"installed"`
}

// VersionsPayload 是「版本管理」弹窗需要的全部数据。
type VersionsPayload struct {
	Installed      []VersionEntry  `json:"installed"`
	Remote         []RemoteVersion `json:"remote"`
	ActiveVersion  string          `json:"activeVersion"`
	CurrentVersion string          `json:"currentVersion"`
	Latest         string          `json:"latest"`
	Running        bool            `json:"running"`
	Managed        bool            `json:"managed"`
	// Disabled 表示用户点过「停用」：记录里还留着版本路径，但不使用它。
	Disabled bool   `json:"disabled"`
	Platform string `json:"platform"`
	// ActiveBroken 表示当前选中的那个版本在本机跑不起来（0.1.2 之前在
	// Linux 上装的是桌面版，缺 WebKitGTK 库）。只有在 magpie 没运行时才探测，
	// 否则没必要为一个正在正常工作的进程多跑一次。
	ActiveBroken bool   `json:"activeBroken"`
	Error        string `json:"error,omitempty"`
}

// assetName 按当前平台挑官方资产名。参考 release 的命名：
// magpie-cli-linux-amd64 / magpie-cli-linux-arm64 /
// magpie-darwin-amd64 / magpie-darwin-arm64 /
// magpie-windows-amd64.exe / magpie-windows-arm64.exe
//
// Linux 上必须用 magpie-cli-* 而不是 magpie-linux-*：后者是桌面版，链接了
// WebKitGTK/GTK3（release 说明写着 needs GTK 3 and WebKitGTK 4.1），
// 在服务器/容器里没有这些库，一启动就 `error while loading shared libraries:
// libwebkit2gtk-4.1.so.0`。控制台只需要它跑 `magpie web`，CLI 版内置了同一套
// 网页界面，体积还小 10MB。
func assetName() string {
	arch := runtime.GOARCH
	switch runtime.GOOS {
	case "windows":
		return "magpie-windows-" + arch + ".exe"
	case "darwin":
		return "magpie-darwin-" + arch
	default:
		return "magpie-cli-linux-" + arch
	}
}

func binaryFileName() string {
	if runtime.GOOS == "windows" {
		return "magpie.exe"
	}
	return "magpie"
}

func (s *server) versionsDir() string {
	return filepath.Join(s.store.Dir(), "magpie", "versions")
}

func (s *server) versionPath(version string) string {
	return filepath.Join(s.versionsDir(), version, binaryFileName())
}

// listInstalledVersions 扫描版本目录，按版本号从新到旧排序。
func (s *server) listInstalledVersions() []VersionEntry {
	dir := s.versionsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []VersionEntry{}
	}
	cfg := s.store.Get()
	activePath := cfg.MagpieBin
	out := make([]VersionEntry, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name(), binaryFileName())
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() {
			continue
		}
		same, _ := filepath.Abs(p)
		out = append(out, VersionEntry{
			Version:     e.Name(),
			Path:        p,
			SizeBytes:   fi.Size(),
			InstalledAt: fi.ModTime(),
			Active:      same == activePath,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return compareVersions(out[i].Version, out[j].Version) > 0
	})
	return out
}

var (
	remoteCache   []RemoteVersion
	remoteCacheAt time.Time
)

type githubRelease struct {
	TagName     string    `json:"tag_name"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// fetchRemoteVersions 拉 GitHub 版本列表。失败时返回缓存（可能为空）+ 错误信息，
// 不让版本弹窗整体报错。
func (s *server) fetchRemoteVersions(ctx context.Context, force bool) ([]RemoteVersion, string) {
	if !force && remoteCache != nil && time.Since(remoteCacheAt) < 10*time.Minute {
		return remoteCache, ""
	}
	cfg := s.store.Get()
	apiURL := fmt.Sprintf("%s?per_page=%d", githubRepoAPI, releasesPerPage)
	client := httpClientFor(cfg, 15*time.Second)

	var lastErr error
	urls := []string{apiURL}
	if cfg.GithubMirror != "" {
		urls = append(urls, mirrorURL(cfg.GithubMirror, apiURL))
	}
	var rels []githubRelease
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
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("GitHub 返回 %d", resp.StatusCode)
			continue
		}
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if err := json.Unmarshal(body, &rels); err != nil {
			lastErr = fmt.Errorf("解析 GitHub 返回失败")
			continue
		}
		lastErr = nil
		break
	}
	if lastErr != nil {
		if remoteCache != nil {
			return remoteCache, lastErr.Error()
		}
		return []RemoteVersion{}, lastErr.Error()
	}

	asset := assetName()
	installed := map[string]bool{}
	for _, v := range s.listInstalledVersions() {
		installed[v.Version] = true
	}
	out := make([]RemoteVersion, 0, len(rels))
	for _, rel := range rels {
		if rel.Draft || rel.Prerelease {
			continue
		}
		ver := strings.TrimPrefix(rel.TagName, "v")
		rv := RemoteVersion{Version: ver, Published: rel.PublishedAt, Installed: installed[ver]}
		for _, a := range rel.Assets {
			if a.Name == asset {
				rv.Asset = a.Name
				rv.SizeBytes = a.Size
				break
			}
		}
		if rv.Asset == "" {
			continue // 这个版本没有当前平台的包
		}
		out = append(out, rv)
	}
	remoteCache = out
	remoteCacheAt = time.Now()
	return out, ""
}

func (s *server) handleVersions(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("refresh") != ""
	remote, errMsg := s.fetchRemoteVersions(r.Context(), force)
	installed := s.listInstalledVersions()

	activeVersion := ""
	for _, v := range installed {
		if v.Active {
			activeVersion = v.Version
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	st := s.mgr.Status(ctx)

	payload := VersionsPayload{
		Installed:      installed,
		Remote:         remote,
		ActiveVersion:  activeVersion,
		CurrentVersion: st.Version,
		Latest:         "",
		Running:        st.Running,
		Managed:        st.Managed,
		Disabled:       st.Disabled,
		Platform:       runtime.GOOS + "/" + runtime.GOARCH,
		Error:          errMsg,
	}
	if len(remote) > 0 {
		payload.Latest = remote[0].Version
	}
	// magpie 没在跑时顺手试跑一下当前选中的二进制：如果是「装了但起不来」
	// （典型是 0.1.2 之前 Linux 上错装的桌面版），前端就能直接提示原因，
	// 而不是让用户对着一句「未运行」猜。停用状态不探测——那不是坏了，是用户的选择。
	if !st.Running && !payload.Disabled {
		cfg := s.store.Get()
		if bin := cfg.MagpieBin; bin != "" {
			if fi, err := os.Stat(bin); err == nil && !fi.IsDir() {
				if _, err := probeBinaryEnv(bin, magpieEnv(cfg)); err != nil {
					payload.ActiveBroken = true
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, payload)
}

// ---------- 下载 ----------

type installJob struct {
	mu       sync.Mutex
	running  bool
	version  string
	phase    string // downloading | verifying | done | error | cancelled
	received int64
	total    int64
	errMsg   string
	cancel   context.CancelFunc
}

type InstallStatus struct {
	Running  bool   `json:"running"`
	Version  string `json:"version"`
	Phase    string `json:"phase"`
	Received int64  `json:"received"`
	Total    int64  `json:"total"`
	Error    string `json:"error,omitempty"`
}

func (s *server) installStatus() InstallStatus {
	j := s.install
	j.mu.Lock()
	defer j.mu.Unlock()
	return InstallStatus{
		Running:  j.running,
		Version:  j.version,
		Phase:    j.phase,
		Received: j.received,
		Total:    j.total,
		Error:    j.errMsg,
	}
}

func (s *server) handleVersionInstallStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.installStatus())
}

func (s *server) handleVersionInstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version string `json:"version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	ver := strings.TrimPrefix(strings.TrimSpace(body.Version), "v")
	if ver == "" {
		writeErr(w, http.StatusBadRequest, "缺少版本号")
		return
	}

	j := s.install
	j.mu.Lock()
	if j.running {
		cur := j.version
		j.mu.Unlock()
		writeErr(w, http.StatusConflict, "正在下载 "+cur+"，请等它完成")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.running = true
	j.version = ver
	j.phase = "downloading"
	j.received = 0
	j.total = 0
	j.errMsg = ""
	j.cancel = cancel
	j.mu.Unlock()

	logInfo("开始下载 magpie %s（%s）", ver, assetName())
	go s.runInstall(ctx, ver)

	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "version": ver})
}

// handleVersionInstallCancel 中止正在进行的下载。
//
// 下载是 goroutine 里跑的，这里只负责取消 context：HTTP 请求随即中断、
// .part 文件由 runInstall 自己删掉，状态变成 cancelled。没在下载时返回 409，
// 免得前端误以为点了一下就成功了。
func (s *server) handleVersionInstallCancel(w http.ResponseWriter, r *http.Request) {
	j := s.install
	j.mu.Lock()
	if !j.running {
		j.mu.Unlock()
		writeErr(w, http.StatusConflict, "当前没有正在进行的下载")
		return
	}
	ver := j.version
	cancel := j.cancel
	// 先标记，避免 runInstall 在取消生效前把状态改成 done。
	// running 也要立刻落回 false：请求已经中断，这里不落，前端会一直看到
	// 「正在下载」，再点一次取消还会返回 200。
	j.phase = "cancelled"
	j.errMsg = ""
	j.running = false
	j.cancel = nil
	j.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	logInfo("已取消下载 magpie %s", ver)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": ver})
}

func (s *server) setInstallPhase(phase string, errMsg string) {
	j := s.install
	j.mu.Lock()
	// 已经被取消的下载不再接受后续阶段（下载中断后 runInstall 还会走到
	// verifying/done 分支），否则前端会看到「取消了但又装好了」。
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

type progressReader struct {
	r        io.Reader
	onBytes  func(int64)
	received int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.received += int64(n)
		p.onBytes(p.received)
	}
	return n, err
}

func (s *server) runInstall(ctx context.Context, ver string) {
	cfg := s.store.Get()
	asset := assetName()
	rawURL := fmt.Sprintf("%s/v%s/%s", githubDownload, ver, asset)

	dir := filepath.Join(s.versionsDir(), ver)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.failInstall("无法创建版本目录：" + err.Error())
		return
	}
	dst := filepath.Join(dir, binaryFileName())
	part := dst + ".part"
	// 无论怎么退出（成功/失败/取消）都清掉半成品：留着它只会占空间，
	// 下次下载也会被 os.Create 截断，没有任何用处。
	defer func() {
		if _, err := os.Stat(part); err == nil {
			os.Remove(part)
		}
	}()

	// 下载（不设总超时，94MB 在慢速网络上可能要好几分钟）。
	// 加速源放在前面，但它经常挂（TLS 超时、502），所以失败后要回落到直连，
	// 否则用户明明能直连下载却因为设了一个坏镜像而完全装不了版本。
	urls := []string{}
	if cfg.GithubMirror != "" {
		urls = append(urls, mirrorURL(cfg.GithubMirror, rawURL))
	}
	urls = append(urls, rawURL)

	client := httpClientFor(cfg, 0)
	var resp *http.Response
	var errs []string
	for _, u := range urls {
		if ctx.Err() != nil {
			return // 已取消：状态由 handleVersionInstallCancel 置好
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			errs = append(errs, "地址不合法："+err.Error())
			continue
		}
		req.Header.Set("User-Agent", "magpie-bridge/"+consoleVersion)
		r, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			errs = append(errs, shortURLHost(u)+"："+err.Error())
			logWarn("从 %s 下载失败，换下一个地址：%v", u, err)
			continue
		}
		if r.StatusCode != http.StatusOK {
			errs = append(errs, fmt.Sprintf("%s：HTTP %d", shortURLHost(u), r.StatusCode))
			r.Body.Close()
			logWarn("从 %s 下载失败：HTTP %d", u, r.StatusCode)
			continue
		}
		resp = r
		logInfo("从 %s 下载 magpie %s", u, ver)
		break
	}
	if resp == nil {
		if ctx.Err() != nil {
			return
		}
		if len(errs) == 0 {
			errs = append(errs, "没有可用的下载地址")
		}
		s.failInstall("下载失败（" + strings.Join(errs, "；") + "）")
		return
	}
	defer resp.Body.Close()
	s.install.mu.Lock()
	s.install.total = resp.ContentLength
	s.install.mu.Unlock()

	f, err := os.Create(part)
	if err != nil {
		s.failInstall("无法写入文件：" + err.Error())
		return
	}
	h := sha256.New()
	pr := &progressReader{r: io.TeeReader(resp.Body, h), onBytes: func(n int64) {
		s.install.mu.Lock()
		s.install.received = n
		s.install.mu.Unlock()
	}}
	_, copyErr := io.Copy(f, pr)
	closeErr := f.Close()
	if copyErr != nil {
		if ctx.Err() != nil {
			logInfo("magpie %s 下载已取消", ver)
			return
		}
		s.failInstall("下载中断：" + copyErr.Error())
		return
	}
	if closeErr != nil {
		s.failInstall("写入失败：" + closeErr.Error())
		return
	}
	got := hex.EncodeToString(h.Sum(nil))

	// 校验：能拿到 SHA256SUMS 就必须匹配；拿不到（镜像不代理该文件）只记警告。
	s.setInstallPhase("verifying", "")
	if want, ok, err := s.fetchChecksum(ctx, cfg, ver, asset); err != nil {
		if ctx.Err() != nil {
			return
		}
		logWarn("无法获取 SHA256SUMS，跳过校验：%v", err)
	} else if ok && !strings.EqualFold(got, want) {
		s.failInstall("SHA-256 校验失败：期望 " + want + "，实际 " + got)
		return
	}

	if ctx.Err() != nil {
		return
	}
	if err := os.Rename(part, dst); err != nil {
		s.failInstall("保存失败：" + err.Error())
		return
	}
	_ = os.Chmod(dst, 0o755)
	// 下完就试跑一次：缺动态库 / 架构不符这类问题要在这里暴露，
	// 而不是等用户切过去、点了启动才发现起不来。
	if out, err := probeBinaryEnv(dst, magpieEnv(cfg)); err != nil {
		os.Remove(dst)
		s.failInstall("下载的 magpie 无法在当前系统运行：" + out)
		return
	}
	logInfo("magpie %s 下载完成（%s，SHA-256 %s）", ver, humanBytes(fileSize(dst)), got)
	s.setInstallPhase("done", "")
	remoteCache = nil // 让下次列表刷新 installed 标记
}

func (s *server) failInstall(msg string) {
	logError("安装 magpie 失败：%s", msg)
	s.setInstallPhase("error", msg)
}

// fetchChecksum 读 release 里的 SHA256SUMS，返回目标资产的期望哈希。
// ok=false 表示文件里没有这条记录。
func (s *server) fetchChecksum(ctx context.Context, cfg Config, ver, asset string) (string, bool, error) {
	raw := fmt.Sprintf("%s/v%s/SHA256SUMS", githubDownload, ver)
	urls := []string{raw}
	if cfg.GithubMirror != "" {
		urls = append([]string{mirrorURL(cfg.GithubMirror, raw)}, raw)
	}
	client := httpClientFor(cfg, 20*time.Second)
	var lastErr error
	for _, u := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		if readErr != nil {
			lastErr = readErr
			continue
		}
		sc := bufio.NewScanner(strings.NewReader(string(body)))
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 {
				continue
			}
			name := strings.TrimPrefix(fields[1], "*")
			if name == asset {
				return fields[0], true, nil
			}
		}
		return "", false, nil
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的地址")
	}
	return "", false, lastErr
}

// ---------- 切换、停用与删除 ----------

// handleVersionDisable 停用当前版本：停掉 magpie，并且不再使用这个版本。
//
// 用户的语义是「停用就是不使用了」：进程要停，但**不自动切到别的版本**——
// 换版本必须是用户自己点「切换并启动」。所以这里只把 MagpieDisabled 打开，
// MagpieBin 保留着，界面上还能看出停用的是哪个版本。
func (s *server) handleVersionDisable(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version string `json:"version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	ver := strings.TrimPrefix(strings.TrimSpace(body.Version), "v")
	if ver != "" {
		cfg := s.store.Get()
		if same, _ := filepath.Abs(s.versionPath(ver)); cfg.MagpieBin != "" && same != cfg.MagpieBin {
			writeErr(w, http.StatusBadRequest, "只能停用当前正在使用的版本")
			return
		}
	}
	if _, err := s.store.Update(func(c *Config) error {
		c.MagpieDisabled = true
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	if err := s.mgr.Stop(); err != nil {
		// 没在运行也算停用成功，只是没东西可停。
		logInfo("停用版本时 magpie 未在运行：%v", err)
	}
	logInfo("已停用 magpie 版本 %s", firstNonEmpty(ver, "（当前版本）"))
	s.mgr.notify()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "disabled": true})
}

func (s *server) handleVersionActivate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version string `json:"version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	ver := strings.TrimPrefix(strings.TrimSpace(body.Version), "v")
	p := s.versionPath(ver)
	if fi, err := os.Stat(p); err != nil || fi.IsDir() {
		writeErr(w, http.StatusNotFound, "该版本尚未安装")
		return
	}

	cfg := s.store.Get()
	oldBin := cfg.MagpieBin
	// 切换前先确认这个二进制在本机能跑：不能跑就别切，否则用户会以为切换成功，
	// 实际 magpie 再也起不来（0.1.1 之前 Linux 上装的桌面版就是这样）。
	if out, err := probeBinaryEnv(p, magpieEnv(cfg)); err != nil {
		writeErr(w, http.StatusBadRequest, "这个版本无法在当前系统运行："+out)
		return
	}
	if _, err := s.store.Update(func(c *Config) error {
		c.MagpieBin = p
		// 切换即重新启用：用户点这个按钮就是要用它。
		c.MagpieDisabled = false
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	logInfo("magpie 已切换到 %s（%s）", ver, p)

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	st := s.mgr.Status(ctx)

	// 「切换并启动」：正在跑就重启换成新二进制，没在跑就直接启动。
	go func() {
		if st.Running && st.Managed {
			if oldBin != p {
				if err := s.mgr.Restart(); err != nil {
					logError("切换版本后重启 magpie 失败：%v", err)
					return
				}
			}
		} else if !st.Running {
			if err := s.mgr.Start(); err != nil {
				logError("切换版本后启动 magpie 失败：%v", err)
				return
			}
		} else {
			// 在跑但归别人管（系统启动的）：不擅自动它，让用户自己重启。
			return
		}
		if s.mgr.waitReady(90 * time.Second) {
			s.applyUIMode()
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"version":     ver,
		"needRestart": st.Running && !st.Managed,
	})
}

func (s *server) handleVersionDelete(w http.ResponseWriter, r *http.Request) {
	ver := strings.TrimPrefix(strings.TrimSpace(r.PathValue("version")), "v")
	if ver == "" || strings.ContainsAny(ver, `/\`) || strings.Contains(ver, "..") {
		writeErr(w, http.StatusBadRequest, "版本号不合法")
		return
	}
	cfg := s.store.Get()
	dir := filepath.Join(s.versionsDir(), ver)
	// 正在用的版本不能直接删：先停用（停用会停掉进程），再删。
	// 删除本身**不自动切换**到别的版本 —— 换版本必须是用户主动点「切换并启动」。
	if same, _ := filepath.Abs(s.versionPath(ver)); cfg.MagpieBin != "" && same == cfg.MagpieBin && !cfg.MagpieDisabled {
		writeErr(w, http.StatusBadRequest, "当前正在使用这个版本，先停用它再删除")
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除失败："+err.Error())
		return
	}
	// 删掉的正好是记录里的那个版本，就把记录也清掉，免得界面一直显示一个不存在的版本。
	if same, _ := filepath.Abs(s.versionPath(ver)); cfg.MagpieBin != "" && same == cfg.MagpieBin {
		_, _ = s.store.Update(func(c *Config) error {
			c.MagpieBin = ""
			c.MagpieDisabled = false
			return nil
		})
	}
	logInfo("已删除 magpie 版本 %s", ver)
	remoteCache = nil
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
