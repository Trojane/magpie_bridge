// fnosAuth.ts —— 飞牛「独立 Web」目录授权（/app-auth/pick-user-file）
//
// 两种场景用不到 SDK 的宿主桥接，只能走平台提供的网页授权页：
//   - 飞牛 App 1.38.0 之前的内置 WebView（原生 pickUserFile 对个人目录授权报 errcode 1003103，
//     见 utils/fnosApp.ts 的 fnosAppNeedsWebDirectoryAuth）；
//   - 顶层浏览器里直接打开控制台（不在飞牛桌面的 iframe 里，没有宿主可桥接）。
//
// 平台给出的授权页地址：
//
//   GET <fnOS 地址>/app-auth/pick-user-file
//        ?appName=<应用名>&redirectUri=<回跳地址>&state=<随机串>&directory=true
//
// 用户在授权页里选好目录后，页面会 location.replace 到 redirectUri，并把结果放在 query 里：
// status / method / appName / state / path（JSON 数组）/ error。
//
// App 的 WebView 没有多窗口支持，授权只能**同窗口跳转**：redirectUri 指回控制台自己的设置页，
// 授权完成后整页回到设置页，由 SettingsView 在挂载时消费 query 里的结果。
// 顶层浏览器则用 window.open 打开授权页，结果经 callback.html 用 postMessage 回传。

export interface FnosAuthReturn {
  status: 'success' | 'cancel' | 'error'
  error?: string
  method?: string
  appName?: string
  state?: string
  path: string[]
}

/** sessionStorage 里记一次授权的 state，用来校验同窗口跳转回来的确实是这一次 */
const AUTH_STATE_KEY = 'magpieconsole:fnos-app-auth-state'

/** 授权页可能带回来的参数，消费完后要从地址栏清掉 */
const AUTH_RETURN_PARAMS = ['status', 'method', 'appName', 'state', 'path', 'error'] as const

/**
 * 飞牛授权页所在的 origin
 *
 * - 飞牛本地访问（App / 桌面 iframe）：页面在 `/app/...` 下，授权页与它同一个 origin；
 * - 独立 Web / 端口访问：控制台可能在 `http://<host>:8100`，授权页要回到 5666 端口；
 * - HTTPS 且 443 端口（含反代）也与它同一个 origin。
 *
 * 依据都是从当前访问地址推断，用户不需要做任何配置。
 */
export function fnosAuthBase(): string {
  const { origin, pathname, protocol, hostname, port } = window.location

  if (/^\/app(?:\/|$)/.test(pathname)) return origin

  if (protocol === 'https:' && (port === '' || port === '443')) return origin

  return `${protocol}//${hostname}:5666`
}

/** 控制台设置页的地址：授权完成后回到这里。 */
export function fnosAuthReturnURL(): string {
  // document.baseURI 已含运行时注入的 <base href>（反代前缀）
  const url = new URL(document.baseURI)
  url.searchParams.set('view', 'settings')
  return url.toString()
}

export interface BuildFnosAuthURLOptions {
  appName: string
  redirectUri: string
  state: string
  directory?: boolean
}

/** 拼装平台网页授权地址，字段与官方 SDK 的 buildAppAuthUrl 保持一致 */
export function buildFnosAuthURL(opts: BuildFnosAuthURLOptions): string {
  const url = new URL('/app-auth/pick-user-file', fnosAuthBase())
  url.searchParams.set('appName', opts.appName)
  url.searchParams.set('redirectUri', opts.redirectUri)
  url.searchParams.set('state', opts.state)
  if (opts.directory) url.searchParams.set('directory', 'true')
  // 侧栏分组与桌面 / 独立 Web 的目录选择器保持一致
  url.searchParams.set('sidebarGroup', 'myFiles,external,favorites,team')
  return url.toString()
}

/** 记住本次授权的 state，同窗口跳转回来时校验用 */
export function rememberFnosAuthState(state: string): void {
  try {
    sessionStorage.setItem(AUTH_STATE_KEY, state)
  } catch {
    /* 隐私模式 / 存储不可用：state 只用于防伪校验，失败不影响授权本身 */
  }
}

/** 取出并清掉记住的 state */
export function takeFnosAuthState(): string {
  try {
    const state = sessionStorage.getItem(AUTH_STATE_KEY) || ''
    sessionStorage.removeItem(AUTH_STATE_KEY)
    return state
  } catch {
    return ''
  }
}

/** 解析授权页带回来的参数；地址上没有 status 时返回 null */
export function readFnosAuthReturn(search = window.location.search): FnosAuthReturn | null {
  const q = new URLSearchParams(search)
  const rawStatus = q.get('status')
  if (!rawStatus) return null

  let paths: string[] = []
  const rawPath = q.get('path')
  if (rawPath) {
    try {
      const parsed: unknown = JSON.parse(rawPath)
      if (Array.isArray(parsed)) {
        paths = parsed.filter((item): item is string => typeof item === 'string' && item !== '')
      }
    } catch {
      /* path 解析失败按没有路径处理，仍按 status 提示 */
    }
  }

  return {
    status: rawStatus === 'success' || rawStatus === 'cancel' ? rawStatus : 'error',
    error: q.get('error') || undefined,
    method: q.get('method') || undefined,
    appName: q.get('appName') || undefined,
    state: q.get('state') || undefined,
    path: paths,
  }
}

/** 清掉地址栏里的授权返回参数（保留 view 参数） */
export function stripFnosAuthReturn(): void {
  const url = new URL(window.location.href)
  let changed = false
  for (const key of AUTH_RETURN_PARAMS) {
    if (url.searchParams.has(key)) {
      url.searchParams.delete(key)
      changed = true
    }
  }
  if (!changed) return
  try {
    // 保留 Vue Router 写在 history.state 里的内部状态
    window.history.replaceState(window.history.state, '', url.toString())
  } catch {
    /* 地址清理失败不影响授权结果 */
  }
}
