// 控制台部署在什么路径下由后端决定：飞牛网关反代时是 /app/magpiebridge，
// 直接用二进制跑时是 /。后端会在 index.html 的 <head> 里注入 <base href="...">，
// 这里读它来推导 API 前缀与路由 base，前端代码因此不用关心自己被挂在哪。
export const basePath: string = (() => {
  if (typeof document === 'undefined') return '/'
  const href = document.querySelector('base')?.getAttribute('href') ?? ''
  if (!href || href === './' || href === '.') return '/'
  return href.endsWith('/') ? href : href + '/'
})()

/** 把相对接口路径拼成带部署前缀的绝对路径。 */
export function apiUrl(path: string): string {
  const clean = path.replace(/^\/+/, '')
  return basePath + clean
}

export class ApiError extends Error {
  status: number
  code?: string
  constructor(message: string, status: number, code?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = {
    method,
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  }
  if (body !== undefined) {
    init.headers = { ...init.headers, 'Content-Type': 'application/json' }
    init.body = JSON.stringify(body)
  }
  let resp: Response
  try {
    resp = await fetch(apiUrl(path), init)
  } catch (e) {
    throw new ApiError('无法连接控制台服务：' + (e instanceof Error ? e.message : String(e)), 0)
  }
  if (resp.status === 204) return undefined as T
  const text = await resp.text()
  let data: unknown = undefined
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = undefined
    }
  }
  if (!resp.ok) {
    const msg = (data as { error?: string } | undefined)?.error || text || `HTTP ${resp.status}`
    throw new ApiError(msg, resp.status)
  }
  return data as T
}

// ---------- 类型（与后端 JSON 一一对应） ----------

export interface MagpieStatus {
  running: boolean
  managed: boolean
  /** 用户点了「停用」：不使用任何版本。 */
  disabled: boolean
  pid: number
  version: string
  serves: string
  window: boolean
  models: number
  mcpHub: boolean
  port: number
  webUrl: string
  startedAt: string | null
  uptimeSec: number
  error?: string
  authError?: string
  consolePid: number
  consoleUptimeSec: number
  consoleVersion: string
  cpuPercent: number
  memUsedMB: number
  memTotalMb: number
  hostname: string
}

export interface Usage {
  period: string
  since: string
  calls: number
  errors: number
  retried: number
  canceled: number
  input: number
  output: number
  cache_read: number
  cache_write: number
  cache_unknown: number
  cache_unknown_calls: number
  reasoning: number
  cost: number
  unpriced: number
  credits: number
  credited: number
  timed: number
  ttft_ms: number
  decode_ms: number
  decode_out: number
  decode_n: number
}

export interface RequestRow {
  route_id: number
  t: string
  agent: string
  agentName: string
  provider: string
  providerName: string
  model: string
  req: string
  served: string
  in: number
  out: number
  cache_read: number
  reasoning: number
  effort: string
  ms: number
  ttft_ms: number
  status: number
  ep: string
  stop: string
  session: string
  credits: number
  cost: number
  priced: boolean
  access: string
  icon: string
}

export interface QuotaWindow {
  name: string
  used: number
  remaining: number
  resetsAt: string
  display: string
  amount: number
  limit: number
  unit: string
  credits: number
  runsOutAt: string
  runsOut: number
}

export interface Quota {
  provider: string
  name: string
  kind: string
  plan: string
  user: string
  windows: QuotaWindow[]
}

/** 访问 magpie 的一条记录：谁（IP + agent）在什么时候调过网关。 */
export interface AccessRecord {
  id: string
  ip: string
  agent: string
  agentLabel: string
  lastSeen: string
  count: number
  lastModel: string
  lastStatus: number
}

export interface UpdateInfo {
  current: string
  latest: string
  hasUpdate: boolean
  url: string
  published: string
  notes: string
  checkedAt: string
  error?: string
}

export interface VersionEntry {
  version: string
  path: string
  sizeBytes: number
  installedAt: string
  active: boolean
}

export interface RemoteVersion {
  version: string
  published: string
  asset: string
  sizeBytes: number
  installed: boolean
}

export interface VersionsPayload {
  installed: VersionEntry[]
  remote: RemoteVersion[]
  activeVersion: string
  currentVersion: string
  latest: string
  running: boolean
  managed: boolean
  disabled: boolean
  platform: string
  activeBroken: boolean
  error?: string
}

export interface InstallStatus {
  running: boolean
  version: string
  phase: 'downloading' | 'verifying' | 'done' | 'error' | 'cancelled' | ''
  received: number
  total: number
  error?: string
}

export interface BackupStatus {
  running: boolean
  kind: 'backup' | 'restore' | ''
  phase: 'scanning' | 'writing' | 'extracting' | 'done' | 'error' | 'cancelled' | ''
  name: string
  bytes: number
  totalBytes: number
  files: number
  error?: string
}

export interface OverviewPayload {
  status: MagpieStatus
  usage: Usage | null
  quotas: Quota[]
  requests: RequestRow[]
  access: AccessRecord[]
  settings: Settings
  update: UpdateInfo | null
}

export interface Settings {
  magpiePort: number
  magpieBin: string
  /** 用户停用了 magpie：不使用任何版本，启动按钮也点不动。 */
  magpieDisabled: boolean
  magpieDataDir: string
  magpieLogFile: string
  magpieUiMode: string
  /** magpie 网页界面的端口，0 = 自动发现。 */
  magpieWebPort: number
  /** 自动发现后实际在用的网页端口，0 = 没找到（magpie 没开启网页界面）。 */
  magpieWebPortActive: number
  /** 手填的 magpie 网关密钥；magpie 跑在容器里时（宿主机看不到它的数据目录）才需要。 */
  magpieGatewayKey: string
  backupDir: string
  extraDirs: { id: string; path: string; label?: string; addedAt: string }[]
  updateCheck: boolean
  githubMirror: string
  /** 鹊桥自己出站用的代理：下载版本、查 release、检查更新。 */
  httpProxy: string
  /** magpie 进程出站用的代理，通过 HTTP_PROXY/HTTPS_PROXY 注入子进程。 */
  magpieProxy: string
  consoleVersion: string
  dataDir: string
  magpieWebUrl: string
}

export interface DirEntry {
  id: string
  path: string
  label?: string
  kind: 'magpie-data' | 'backup' | 'extra'
  exists: boolean
  sizeBytes: number
  entries: number
  addedAt?: string
  readOnly: boolean
}

export interface BackupFile {
  name: string
  path: string
  sizeBytes: number
  createdAt: string
}

// ---------- 接口封装 ----------

export const api = {
  overview: () => request<OverviewPayload>('GET', 'api/overview'),
  status: () => request<MagpieStatus>('GET', 'api/status'),
  startMagpie: () => request<{ ok: boolean }>('POST', 'api/magpie/start'),
  stopMagpie: () => request<{ ok: boolean }>('POST', 'api/magpie/stop'),
  restartMagpie: () => request<{ ok: boolean }>('POST', 'api/magpie/restart'),

  access: () => request<{ data: AccessRecord[] }>('GET', 'api/access'),

  logs: () => request<{ content: string; consoleLog: string; magpieLog: string }>('GET', 'api/logs'),

  usage: (period = '30d') => request<Usage>('GET', `api/usage?period=${encodeURIComponent(period)}`),
  requests: (limit = 20) => request<{ rows: RequestRow[] }>('GET', `api/usage/requests?limit=${limit}`),
  quotas: () => request<{ data: Quota[] }>('GET', 'api/quotas'),
  accounts: () => request<{ data: unknown[] }>('GET', 'api/accounts'),
  models: () => request<{ data: unknown[]; count: number }>('GET', 'api/models'),

  getSettings: () => request<Settings>('GET', 'api/settings'),
  saveSettings: (s: Settings) => request<Settings>('PUT', 'api/settings', s),
  gatewayKey: () =>
    request<{ magpieGatewayKey: string; inMagpie: boolean }>('GET', 'api/settings/gateway-key'),
  regenerateGatewayKey: () =>
    request<{ ok: boolean; magpieGatewayKey: string }>('POST', 'api/settings/gateway-key/regenerate'),

  directories: () => request<{ data: DirEntry[] }>('GET', 'api/directories'),
  addDirectory: (path: string, label: string) =>
    request<{ id: string }>('POST', 'api/directories', { path, label }),
  removeDirectory: (id: string) => request<{ ok: boolean }>('DELETE', `api/directories/${encodeURIComponent(id)}`),

  backups: () => request<{ data: BackupFile[]; dir: string; error?: string }>('GET', 'api/backups'),
  /** 开始备份，服务端异步执行，立刻返回 202 + 备份文件名。 */
  createBackup: () => request<{ ok: boolean; name: string }>('POST', 'api/backups'),
  /** 开始恢复，服务端异步执行（先写恢复前快照）。 */
  restoreBackup: (name: string) => request<{ ok: boolean; name: string }>('POST', 'api/backups/restore', { name }),
  backupStatus: () => request<BackupStatus>('GET', 'api/backups/status'),
  cancelBackup: () => request<{ ok: boolean }>('POST', 'api/backups/cancel'),
  deleteBackup: (name: string) => request<{ ok: boolean }>('DELETE', `api/backups/${encodeURIComponent(name)}`),

  updateInfo: (refresh = false) => request<UpdateInfo>('GET', `api/update${refresh ? '?refresh=1' : ''}`),

  versions: (refresh = false) => request<VersionsPayload>('GET', `api/versions${refresh ? '?refresh=1' : ''}`),
  installVersion: (version: string) =>
    request<{ ok: boolean; version: string }>('POST', 'api/versions/install', { version }),
  installStatus: () => request<InstallStatus>('GET', 'api/versions/install/status'),
  cancelInstall: () => request<{ ok: boolean; version: string }>('POST', 'api/versions/install/cancel'),
  activateVersion: (version: string) =>
    request<{ ok: boolean; version: string; needRestart: boolean }>('POST', 'api/versions/activate', { version }),
  disableVersion: (version: string) =>
    request<{ ok: boolean; disabled: boolean }>('POST', 'api/versions/disable', { version }),
  deleteVersion: (version: string) =>
    request<{ ok: boolean }>('DELETE', `api/versions/${encodeURIComponent(version)}`),

  /** 运行时信息：平台注入的应用名等（目录授权页必须带 appName）。 */
  runtime: () => request<{ appName: string }>('GET', 'api/runtime'),
}

/** SSE 地址：带上部署前缀，EventSource 才能连对。 */
export function sseUrl(path: string): string {
  return apiUrl(path)
}
