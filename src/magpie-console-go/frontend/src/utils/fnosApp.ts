// fnosApp.ts —— 判断当前页面是否运行在飞牛 App 的内置 WebView 里，并读取 App 版本
//
// 飞牛 App 的 WebView 在 UA 里带 `FNAppType/<类型>` 与 `FNAppVer/<版本>`。
// 只有 App 内（与飞牛桌面、普通浏览器都不同）才需要按版本分流目录授权：
// **1.38.0 之前**的 App 里，SDK 原生 pickUserFile 对个人目录授权会被平台按
// 「应用共享授权」处理并报鉴权异常（errcode 1003103），必须改走平台的网页授权页
// （见 utils/fnosAuth.ts）；1.38.0 起官方修复，直接用原生选择器。

/** 飞牛 App 原生目录选择器修好个人目录授权的最低版本 */
export const FNOS_APP_NATIVE_DIRECTORY_FIX = '1.38.0'

export function isFnosApp(userAgent = navigator.userAgent || ''): boolean {
  return /FNAppType\//.test(userAgent)
}

/** 从 UA 里读 App 版本（`FNAppVer/1.37.3`）；不是飞牛 App 或 UA 缺这个字段时为 null */
export function fnosAppVersion(userAgent = navigator.userAgent || ''): string | null {
  const match = /FNAppVer\/(\d+(?:\.\d+)*)/.exec(userAgent)
  return match ? match[1] : null
}

/** 版本号按数字逐段比较：1.37.10 < 1.38.0，1.38 等价于 1.38.0；当前版本读不到时为 false */
export function isFnosAppAtLeast(version: string, userAgent = navigator.userAgent || ''): boolean {
  const current = fnosAppVersion(userAgent)
  if (!current) return false
  const left = current.split('.').map((part) => Number.parseInt(part, 10) || 0)
  const right = version.split('.').map((part) => Number.parseInt(part, 10) || 0)
  const length = Math.max(left.length, right.length)
  for (let i = 0; i < length; i += 1) {
    const a = left[i] ?? 0
    const b = right[i] ?? 0
    if (a !== b) return a > b
  }
  return true
}

/**
 * 目录授权是否必须走平台的网页授权页（同窗口跳转）。
 * 只在飞牛 App 内、且版本低于 1.38.0 时为 true；版本未知的 App 也按旧版处理，走更稳的那条路。
 */
export function fnosAppNeedsWebDirectoryAuth(userAgent = navigator.userAgent || ''): boolean {
  return isFnosApp(userAgent) && !isFnosAppAtLeast(FNOS_APP_NATIVE_DIRECTORY_FIX, userAgent)
}
