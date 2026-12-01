# 鹊桥 · Magpie 控制台

[magpie](https://github.com/yetone/magpie) 是一个本地 LLM 网关：它把多个订阅账号、API Key 聚合成一套 OpenAI / Anthropic / Gemini 兼容接口。鹊桥是它的**观察面板**——看它是否在跑、额度还剩多少、最近的请求长什么样、日志里有没有异常，以及管理 magpie 的数据目录与备份。

它不替代 magpie 自带的网页界面（那个界面管 providers、routing、plugins），而是补上运维视角：一个能长期挂在飞牛 NAS 上、手机上也能打开的轻量控制台。

- 中文名：鹊桥
- 英文名：Magpie Console
- 包名：`magpiebridge`
- 默认端口：`8100`

## 功能

只保留四个页签，每个页签只做一件事。

### 概览

- **magpie 服务**：运行状态、PID、版本、模型数量、运行时间、主机名；CPU / 内存（从 `/proc` 读）。**只管控鹊桥自己启动的那个 magpie**：判定依据是进程的可执行文件路径——落在 `<数据目录>/magpie/versions/` 下才算（控制台重启过、或升级前由旧控制台拉起的老进程同样认得出来），这时概览页给「停止 / 重启」；程序在别处的 magpie（用户手动起的、系统服务起的）归它自己管，鹊桥不越权去停或换版本，只显示「由系统启动」并说明原因。未运行时只有「启动」，不会出现没有意义的「重启」；停用状态下连「启动」都不摆，只说明去哪儿重新启用。
- **连接信息**：magpie 网页入口与网关地址，各带复制按钮，客户端把网关地址填成 Base URL 即可接入。
- **版本**：显示正在运行的 magpie 版本与 GitHub 最新 release；「版本管理」里可以直接下载、切换、停用、删除 magpie 版本（下载校验 SHA256，切换后自动重启由控制台启动的 magpie），下载过程中可随时取消。**停用**会停止 magpie 运行并且不再使用该版本，但不会自动切到别的版本——只有点「使用」才切换并启动；停用后该版本才能删除，删除同样不会自动切换。Linux 上取的是 `magpie-cli-*`（自带网页界面、不依赖 WebKitGTK），下载与切换前都会先试跑一次，起不来的版本不会装上。
- **额度**：各 provider 的订阅窗口、剩余百分比、重置时间、按当前消耗速度的预计用完时间。
- **用量统计**：近 7 天 / 30 天的请求数、错误数、积分、花费、token 进出、缓存命中、平均首字延迟；展开可看最近 12 条请求明细。
- **访问 magpie 记录**：从 magpie 的 `usage.jsonl` 聚合出谁（IP + 客户端）在什么时候调用过网关、调用次数与最近模型，最多保留 10 条，默认折叠只显示最近 2 条。控制台自己的访问不记录——它由飞牛统一网关鉴权。

### 目录

- **magpie 数据目录**：品牌色高亮的核心目录，显示文件数与占用大小，可一键在飞牛文件管理器里打开。
- **备份目录**：用飞牛原生目录选择器选择（选目录的同时完成授权），选中即保存；改了之后旧备份会自动搬到新目录。
- **自定义目录**：手动添加、加备注、打开、移除。
- **备份 / 恢复**：把 magpie 数据目录打成 `tar.gz`（跳过 `node_modules`、`mcp-npm`、`.git` 这类可重建内容）。备份与恢复都在后台执行，带进度与「取消」；关掉弹窗不会中断，重新打开会自动续上进度。恢复前会自动先存一份 `before-restore-*.tar.gz`，恢复错了还能退回来。

### 设置

- **magpie 连接**：网关端口（1–65535，默认 3425）。控制台与 magpie 永远同机回环，不需要填 ip:端口。网关密钥由控制台自己生成并**在拉起 magpie 之前写进它的 `caller-keys.json`**，不需要用户生成、复制、粘贴：本机上 magpie 对回环免密，带着也没坏处；而在 NAS 上 magpie 常常跑在网桥/容器后面、把控制台当远端，没有密钥就会 401，反复重试还会被 429 限流。容器部署时宿主机看不到容器的数据目录，设置页会显示「未写入 magpie」，这时才需要去 magpie 网页「Gateway › Gateway keys」生成一把粘进来。magpie 自己的网页界面有独立入口（见「技术架构」）。
- **magpie 进程**：是否允许控制台管理进程、magpie 界面形态（完整 / 网关 / 自动）。形态是直接写进 magpie 数据目录里 `settings.json` 的 `gatewayMode`（magpie 会热重载，1 秒左右生效），所以即使 magpie 不是控制台启动的也能改。启动参数由端口自动派生，不再手填；可执行文件路径只读展示，从概览的版本管理里切换。
- **代理与加速**：两个代理分开配——「鹊桥下载代理」只给控制台自己下载版本、检查更新用；「magpie 进程代理」以 `HTTP_PROXY`/`HTTPS_PROXY` 注入 magpie 子进程。都支持 http / https / socks5，留空表示不走代理。另有 GitHub 加速源（内置常用源 + 自定义）。
- **界面与更新**：是否自动检查 magpie 更新、主题、语言。数据目录、日志文件这类路径只在需要时以只读方式展示，不再手填。
- 页脚只显示鹊桥版本号。控制台没有账号体系：登录交给飞牛统一网关，直接访问时只监听 `127.0.0.1`。

### 日志

- 控制台自身的结构化日志（`[MagpieConsole] 时间 [级别] 消息`）与 magpie 的原始日志（`[Magpie] ...`）合并在一条时间线上。
- 按级别（INFO / WARN / ERROR）与来源（控制台 / magpie）筛选，按钮上带条数。
- 「清除」只隐藏当前已有的内容，**切页、刷新后依然保持清除状态**（存在 sessionStorage），新增日志照常显示；只有点「显示全部」才恢复。
- 自动滚动可关；断流超过 8 秒才提示，避免切后台时闪一下。
- 可一键导出（控制台日志 + magpie 日志尾部 2MB）。

## 技术架构

```
┌─────────────────────────────────────────────┐
│ 浏览器 / 飞牛 App                            │
│   Vue 3 + TypeScript + Vite + Pinia         │
│   Tailwind CSS 4（@theme 设计令牌）          │
└───────────────┬─────────────────────────────┘
                │ 同源 HTTP + SSE（长连接）
┌───────────────▼─────────────────────────────┐
│ magpie-bridge（Go，单二进制，纯标准库）      │
│   ├─ 静态资源：go:embed 前端产物              │
│   ├─ 鉴权：交给飞牛统一网关（unix socket）    │
│   ├─ 采集：magpie HTTP API + usage.jsonl      │
│   ├─ 版本：下载 / 校验 / 切换 magpie 二进制   │
│   └─ 管理：数据目录、备份、进程启停            │
└───────────────┬─────────────────────────────┘
                │ http://127.0.0.1:3425
┌───────────────▼─────────────────────────────┐
│ magpie 网关（独立进程，由用户或系统启动）      │
└─────────────────────────────────────────────┘
```

几个刻意的设计取舍：

- **鹊桥只管控自己启动的 magpie。** 判定「是不是我的」看**进程真实的可执行文件路径**而不是内存里的子进程句柄：只有落在 `<数据目录>/magpie/versions/` 下的才算（控制台重启过、或由旧版本控制台拉起的老进程同样认得出来，因为路径没变）。这样用户手动起的、系统服务起的 magpie 不会被鹊桥误停或误换版本——它们不是鹊桥的资产。控制台不会自动拉起 magpie（启动 magpie 由用户在概览页或版本管理里发起），但卸载时必须把自己拉起的那些一起收掉（`cmd/main` 的 `stop-magpie`），否则二进制被删了进程还占着端口，重装后界面会显示一个重启不了的「运行中」。
- **用量与额度来自 magpie 自己的接口**（`/v1/magpie/usage`、`/v1/magpie/quotas`、`/v1/models` 等）；只有「访问 magpie 记录」需要读 magpie 数据目录里的 `usage.jsonl`——因为接口返回的请求明细不含 `client_ip`，而文件是 append-only 的明文 JSONL，读取时只取末尾 512KB 并跳过坏行，格式变化最多让这个卡片变空，不影响其它功能。
- **日志是「tail 文件 + 结构化输出」的混合流。** 控制台自己的日志走 ring buffer（内存 4000 条）+ 文件；magpie 的日志按 300ms 轮询增量读取，首次只读末尾 128KB。两边都通过 SSE 推送快照，前端整份替换，重连后能自愈。
- **SSE 而不是轮询。** 后端推、前端收，省电且移动端更稳；响应头带 `X-Accel-Buffering: no`，否则飞牛网关 / nginx 会把事件攒成一批再发，表现为「要等 30 秒才出结果」。
- **同时监听 TCP 与 unix socket。** 飞牛网关（`trim_http_cgi`）不连端口，而是连应用目录下的 `magpiebridge.sock`（由 `app/ui/config` 的 `gatewaySocket` 指定）。少一个监听，桌面点开就是 Bad Gateway，所以这两个名字必须一致，`tools/build_fpk.py` 里有对应的自检。
- **前端零 UI 框架。** 只有 Vue + Tailwind，图标是内联 SVG（`src/utils/icons.ts`），没有图标库、没有组件库、没有 Web 字体，首屏 gzip 后约 60KB。
- **两个桌面入口。** `app/ui/config` 声明了两个 `.url`：`magpiebridge.console`（鹊桥）与 `magpiebridge.magpie`（magpie 网页）。第二个入口把 magpie 自带的网页界面反代到 `/app/magpiebridge/magpie/`——注入 `<base>`、改写 HTML/JS/CSS 里的根绝对路径、注入 `?k=` cookie，让它在飞牛网关的子路径下也能用。**反代目标端口是自动发现的**，不是写死的「网关端口 + 1」：magpie 自己 `magpie web` 启动时默认 3430，app 的「浏览器访问」看 `<数据目录>/web-page.json`，系统服务看服务单元里的 `--web=`；控制台按这个顺序逐个验证（首页里出现 magpie 才算），找到后才反代，cookie 名也跟着实际端口走。都找不到时（magpie 没开网页界面）给一句能照着做的提示，而不是一串 `dial tcp … connection refused`。magpie 网页管 providers / routing / plugins / sessions，鹊桥管「看状态、管版本、管目录备份、看日志」，各管一段。
- **magpie 是双端口。** `--addr` 是网页 UI 端口，`MAGPIE_ADDR` 是网关端口。鹊桥启动 magpie 时注入 `MAGPIE_ADDR=127.0.0.1:<设置的端口>`，网页端口用「端口 + 1」；网关绑定回环时本机请求免密，所以控制台直连网关不发 Bearer 头。网页密钥（`MAGPIE_WEB_KEY`）只用于反代时注入 cookie，不暴露给用户。

### 目录结构

```
magpie-bridge/
├── src/
│   ├── magpie-bridge-go/
│   │   ├── backend/                 Go 后端（纯标准库）
│   │   │   ├── main.go              入口、中间件、优雅关闭
│   │   │   ├── api.go               路由表
│   │   │   ├── handlers.go          各接口实现
│   │   │   ├── magpie.go            magpie API 客户端
│   │   │   ├── magpie_manager.go    进程探测、启停、清理残留
│   │   │   ├── magpie_manager_test.go 残留进程清理的单元测试
│   │   │   ├── magpieweb.go          magpie 网页子路径反代
│   │   │   ├── logging.go           日志 ring buffer 与 magpie 日志 tail
│   │   │   ├── magpie_access.go     访问 magpie 记录（读 usage.jsonl）与 SSE 封装
│   │   │   ├── versions.go           magpie 版本下载 / 校验 / 切换 / 停用 / 删除
│   │   │   ├── probe.go              二进制试跑与进程输出尾部缓冲
│   │   │   ├── netclient.go          HTTP 客户端（鹊桥下载代理 / 加速源）
│   │   │   ├── backup.go            备份、恢复（异步 + 进度 + 取消）、更新检查
│   │   │   ├── magpie_ui_mode.go    magpie 网页界面形态（完整 / 网关 / 自动）
│   │   │   ├── magpie_auth.go       magpie 网关密钥（手填 / lanKey / caller-keys.json）
│   │   │   ├── magpie_key.go        生成网关密钥并写进 magpie 的 caller-keys.json
│   │   │   ├── magpie_web.go        发现 magpie 网页实例的真实端口与页面密钥
│   │   │   ├── http_helpers.go      JSON / IP / 错误输出
│   │   │   ├── static.go            嵌入资源与 SPA 兜底
│   │   │   ├── config.go            配置读写
│   │   │   ├── detect.go            自动探测 magpie 路径
│   │   │   ├── sysinfo.go           CPU / 内存 / 进程启动时间
│   │   │   ├── proc_unix.go         进程信号与可执行文件路径（Linux，正式构建走这里）
│   │   │   ├── proc_windows.go      同上（只为本机开发编译保留）
│   │   │   └── embed/               构建时拷入的前端产物
│   │   └── frontend/                Vue 前端
│   │       └── src/
│   │           ├── views/           概览 / 目录 / 设置 / 日志
│   │           ├── components/      卡片、弹窗、页头
│   │           ├── composables/     SSE、主题、i18n、弹窗可访问性
│   │           ├── stores/          toast、日志清除状态
│   │           └── utils/           图标、格式化
│   └── magpie-bridge-fpk/          飞牛 FPK 外壳
│       ├── manifest                 应用元数据
│       ├── cmd/                     安装 / 启动 / 停止 / 卸载脚本
│       ├── config/                  权限与共享目录声明
│       └── wizard/                  安装与卸载向导
├── tools/
│   ├── build.py                     前端构建 + 后端交叉编译 + 打包
│   └── build_fpk.py                 FPK 打包与自检
└── docs/
```

## 构建

需要 Go 1.22+、Node 20+、Python 3.9+。

```bash
python tools/build.py                 # 出 x86 包（当前只适配 x86）
python tools/build.py --skip-frontend # 前端没改时跳过
```

产物在 `dist-fpk/magpiebridge_<平台>_<版本>.fpk`，脚本最后会打印字节数与 SHA-256。

Go 不在 PATH 上时可以指定：

```bash
GO_BIN=/path/to/go python tools/build.py
```

## 直接运行（不打包）

```bash
cd src/magpie-bridge-go/backend
go build -o magpie-bridge .
./magpie-bridge --addr 127.0.0.1:8100 --no-open
```

控制台没有登录口令：直接访问时只监听 `127.0.0.1`，通过飞牛网关访问时由网关统一鉴权。

| 参数 | 环境变量 | 说明 |
| --- | --- | --- |
| `--addr` | `MAGPIE_BRIDGE_ADDR` | 监听地址，默认 `127.0.0.1:8100` |
| `--data` | `MAGPIE_BRIDGE_DATA` | 控制台数据目录（配置、日志、已下载的 magpie 版本） |
| `--base` | `MAGPIE_BRIDGE_BASE` | 挂在反代子路径下时的前缀，如 `/app/magpiebridge` |
| `--sock` | `MAGPIE_BRIDGE_SOCK` | 额外监听的 unix socket 路径（飞牛网关通过它访问应用） |
| `--no-open` | `MAGPIE_BRIDGE_NO_OPEN` | 不自动打开浏览器 |
| `--version` | | 打印版本号 |

magpie 自身的位置也可以用环境变量指定：`MAGPIE_BIN`。不指定就按平台惯例自动探测。magpie 的数据目录由它自己按 `os.UserConfigDir()`（`$XDG_CONFIG_HOME` 或 `~/.config`，Windows 上是 `%APPDATA%`）定位；控制台拉起 magpie 时会按「设置 › magpie 数据目录」注入 `XDG_CONFIG_HOME`，所以两边看到的永远是同一个目录。

## 许可

GPL-3.0。
