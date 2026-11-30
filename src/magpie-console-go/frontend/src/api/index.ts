// 控制台部署在什么路径下由后端决定：飞牛网关反代时是 /app/magpieconsole，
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
    // 会话过期/被踢：通知 App 回登录页。单独派发事件，而不是让每个页面各自处理 401，
    // 否则用户会看到「侧边栏还在、内容区一堆报错」的半死状态。
    if (resp.status === 401 && path !== 'api/login') {
      window.dispatchEvent(new CustomEvent('mc:unauthorized'))
    }
    const msg = (data as { error?: string } | undefined)?.error || text || `HTTP ${resp.status}`
    throw new ApiError(msg, resp.status)
  }
  return data as T
}

// ---------- 类型（与后端 JSON 一一对应） ----------

export interface MagpieStatus {
  running: boolean
  managed: boolean
  pid: number
  version: string
  serves: string
  window: boolean
  models: number
  mcpHub: boolean
  addr: string
  url: string
  startedAt: string | null
  uptimeSec: number
  error?: string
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
  runsOut: boolean
}

export interface Quota {
  provider: string
  name: string
  kind: string
  plan: string
  user: string
  windows: QuotaWindow[]
}

export interface Visitor {
  id: string
  ip: string
  userAgent: string
  lastAccess: string
  firstSeen: string
  count: number
  self: boolean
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

export interface OverviewPayload {
  status: MagpieStatus
  usage: Usage | null
  quotas: Quota[]
  requests: RequestRow[]
  visitors: Visitor[]
  settings: Settings
  update: UpdateInfo | null
}

export interface Settings {
  magpieUrl: string
  magpieKey: string
  magpieBin: string
  magpieDataDir: string
  magpieLogFile: string
  magpieArgs: string[]
  manageMagpie: boolean
  backupDir: string
  workspaceDir: string
  extraDirs: { id: string; path: string; label?: string; addedAt: string }[]
  updateCheck: boolean
  consoleVersion: string
  dataDir: string
}

export interface DirEntry {
  id: string
  path: string
  label?: string
  kind: 'magpie-data' | 'backup' | 'workspace' | 'extra'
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

export interface SessionInfo {
  authenticated: boolean
  defaultPassword: boolean
  version: string
}

// ---------- 接口封装 ----------

export const api = {
  session: () => request<SessionInfo>('GET', 'api/session'),
  login: (password: string) => request<{ ok: boolean }>('POST', 'api/login', { password }),
  logout: () => request<{ ok: boolean }>('POST', 'api/logout'),

  overview: () => request<OverviewPayload>('GET', 'api/overview'),
  status: () => request<MagpieStatus>('GET', 'api/status'),
  startMagpie: () => request<{ ok: boolean }>('POST', 'api/magpie/start'),
  stopMagpie: () => request<{ ok: boolean }>('POST', 'api/magpie/stop'),
  restartMagpie: () => request<{ ok: boolean }>('POST', 'api/magpie/restart'),

  visitors: () => request<{ data: Visitor[] }>('GET', 'api/visitors'),
  deleteVisitor: (id: string) => request<{ ok: boolean }>('DELETE', `api/visitors/${encodeURIComponent(id)}`),

  logs: () => request<{ content: string; consoleLog: string; magpieLog: string }>('GET', 'api/logs'),

  usage: (period = '30d') => request<Usage>('GET', `api/usage?period=${encodeURIComponent(period)}`),
  requests: (limit = 20) => request<{ rows: RequestRow[] }>('GET', `api/usage/requests?limit=${limit}`),
  quotas: () => request<{ data: Quota[] }>('GET', 'api/quotas'),
  accounts: () => request<{ data: unknown[] }>('GET', 'api/accounts'),
  models: () => request<{ data: unknown[]; count: number }>('GET', 'api/models'),

  getSettings: () => request<Settings>('GET', 'api/settings'),
  saveSettings: (s: Settings) => request<Settings>('PUT', 'api/settings', s),
  changePassword: (oldPw: string, newPw: string) =>
    request<{ ok: boolean }>('POST', 'api/settings/password', { old: oldPw, new: newPw }),

  directories: () => request<{ data: DirEntry[] }>('GET', 'api/directories'),
  addDirectory: (path: string, label: string) =>
    request<{ id: string }>('POST', 'api/directories', { path, label }),
  removeDirectory: (id: string) => request<{ ok: boolean }>('DELETE', `api/directories/${encodeURIComponent(id)}`),
  setWorkspace: (path: string) => request<{ ok: boolean; workspaceDir: string }>('POST', 'api/directories/workspace', { path }),

  backups: () => request<{ data: BackupFile[]; dir: string; error?: string }>('GET', 'api/backups'),
  createBackup: () => request<BackupFile>('POST', 'api/backups'),
  restoreBackup: (name: string) =>
    request<{ ok: boolean; files: number; needRestart: boolean }>('POST', 'api/backups/restore', { name }),
  deleteBackup: (name: string) => request<{ ok: boolean }>('DELETE', `api/backups/${encodeURIComponent(name)}`),

  updateInfo: (refresh = false) => request<UpdateInfo>('GET', `api/update${refresh ? '?refresh=1' : ''}`),
}

/** SSE 地址：带上部署前缀，EventSource 才能连对。 */
export function sseUrl(path: string): string {
  return apiUrl(path)
}
