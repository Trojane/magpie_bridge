package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type server struct {
	store   *ConfigStore
	client  *MagpieClient
	mgr     *MagpieManager
	baseURL string
	install *installJob
	backup  *backupJob
}

func newServer(store *ConfigStore) *server {
	client := newMagpieClient(store)
	mgr := newMagpieManager(store, client)
	magpieMgr = mgr
	return &server{
		store:   store,
		client:  client,
		mgr:     mgr,
		install: &installJob{},
		backup:  &backupJob{},
	}
}

// routes 组装全部 HTTP 路由。
//
// 没有登录相关接口：控制台由飞牛统一网关鉴权，自身只监听本机端口
// （见 fpk 的 cmd/main），所以这里的接口默认都可访问。
func (s *server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", s.handleHealth)

	mux.HandleFunc("GET /api/overview", s.handleOverview)
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/status/stream", s.handleStatusStream)
	mux.HandleFunc("POST /api/magpie/start", s.handleMagpieStart)
	mux.HandleFunc("POST /api/magpie/stop", s.handleMagpieStop)
	mux.HandleFunc("POST /api/magpie/restart", s.handleMagpieRestart)

	mux.HandleFunc("GET /api/access", s.handleAccess)
	mux.HandleFunc("GET /api/access/stream", s.handleAccessStream)

	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/logs/stream", s.handleLogsStream)
	mux.HandleFunc("GET /api/logs/download", s.handleLogsDownload)

	mux.HandleFunc("GET /api/usage", s.handleUsage)
	mux.HandleFunc("GET /api/usage/requests", s.handleUsageRequests)
	mux.HandleFunc("GET /api/quotas", s.handleQuotas)
	mux.HandleFunc("GET /api/accounts", s.handleAccounts)
	mux.HandleFunc("GET /api/models", s.handleModels)

	mux.HandleFunc("GET /api/settings", s.handleSettingsGet)
	mux.HandleFunc("PUT /api/settings", s.handleSettingsPut)
	// magpie 网关密钥：控制台自动生成并写进 magpie 的 caller-keys.json，
	// 设置页只负责展示与「重新生成」，用户不需要手工复制粘贴。
	mux.HandleFunc("GET /api/settings/gateway-key", s.handleGatewayKeyShow)
	mux.HandleFunc("POST /api/settings/gateway-key/regenerate", s.handleGatewayKeyRegenerate)

	// 平台注入的运行时信息（应用名）：飞牛网页授权页 /app-auth/pick-user-file 必须带 appName
	mux.HandleFunc("GET /api/runtime", s.handleRuntime)

	mux.HandleFunc("GET /api/directories", s.handleDirectories)
	mux.HandleFunc("POST /api/directories", s.handleDirectoryAdd)
	mux.HandleFunc("DELETE /api/directories/{id}", s.handleDirectoryRemove)

	mux.HandleFunc("GET /api/backups", s.handleBackups)
	mux.HandleFunc("POST /api/backups", s.handleBackupCreate)
	mux.HandleFunc("GET /api/backups/status", s.handleBackupStatus)
	mux.HandleFunc("POST /api/backups/cancel", s.handleBackupCancel)
	mux.HandleFunc("POST /api/backups/restore", s.handleBackupRestore)
	mux.HandleFunc("DELETE /api/backups/{name}", s.handleBackupDelete)

	mux.HandleFunc("GET /api/update", s.handleUpdateInfo)

	// magpie 版本管理：本地已安装 + 远程可选，下载后切换
	mux.HandleFunc("GET /api/versions", s.handleVersions)
	mux.HandleFunc("POST /api/versions/install", s.handleVersionInstall)
	mux.HandleFunc("POST /api/versions/install/cancel", s.handleVersionInstallCancel)
	mux.HandleFunc("GET /api/versions/install/status", s.handleVersionInstallStatus)
	mux.HandleFunc("POST /api/versions/activate", s.handleVersionActivate)
	mux.HandleFunc("POST /api/versions/disable", s.handleVersionDisable)
	mux.HandleFunc("DELETE /api/versions/{version}", s.handleVersionDelete)

	// ---- magpie 自己的网页界面（挂在 <base>/magpie/） ----
	// 必须注册在 "/" 之前，Go 1.22 的 mux 按最具体的模式匹配，这里显式声明更清楚。
	mux.Handle(magpieWebPath+"/", s.magpieWebHandler())

	// ---- 前端静态资源 ----
	mux.Handle("/", s.spaHandler())
	return mux
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": consoleVersion,
		"time":    time.Now().Format(time.RFC3339),
	})
}

func (s *server) handleRuntime(w http.ResponseWriter, r *http.Request) {
	appName := strings.TrimSpace(os.Getenv("TRIM_APPNAME"))
	if appName == "" {
		// 没有平台注入（本地开发 / 直接跑二进制）：与 fpk manifest 的 appname 保持一致
		appName = "magpiebridge"
	}
	writeJSON(w, http.StatusOK, map[string]any{"appName": appName})
}

// ---------- 通用小工具 ----------

func decodeJSON(r *http.Request, v any) error {
	defer io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
