// directoryPicker.ts —— 飞牛原生目录选择器的统一入口
//
// 调用方只需要 pickDirectory()：返回选中的目录（服务器上的绝对路径），取消或不可用时返回 null。
// 内部按运行环境分三条路（与 opencode 控制台「目录 → 添加」的做法一致）：
//
//   1. 飞牛 App < 1.38.0：SDK 的原生 pickUserFile 在旧 App 里对个人目录授权会报
//      E_APP_AUTH 1003103，改走平台的网页授权页。App 的 WebView 没有多窗口，只能**同窗口**
//      跳转过去；选完后平台整页跳回设置页（?view=settings&status=…&path=…），由
//      consumeFnosAuthReturn() 在页面挂载时消费，所以这条路 pickDirectory() 返回 null。
//   2. 顶层浏览器 / 独立 Web（SDK 的 isStandaloneWeb）：没有宿主可桥接，用 window.open 打开
//      网页授权页，结果经 callback.html 用 postMessage 回传（onPickedFromCallback）。
//   3. 飞牛桌面 iframe / 飞牛 App ≥ 1.38.0：宿主桥接模式，直接调 sdk.pickUserFile，
//      原生选择器，结果在 result.data 里。
//
// 选目录的同时平台会把该目录授权给本应用，控制台进程随后才能读写它——这是手填路径做不到的，
// 所以备份目录优先用选择器。

import type { FnosAuthReturn } from '@/utils/fnosAuth'
import { useToastStore } from '@/stores/toast'
import { api, apiUrl } from '@/api'
import { useI18n } from '@/composables/useI18n'
import { fnosAppNeedsWebDirectoryAuth } from '@/utils/fnosApp'
import {
  buildFnosAuthURL,
  fnosAuthReturnURL,
  readFnosAuthReturn,
  rememberFnosAuthState,
  stripFnosAuthReturn,
  takeFnosAuthState,
} from '@/utils/fnosAuth'
import { randomId } from '@/utils/randomId'
import { trimAppReady } from '@/utils/trimApp'

/** callback.html 回传结果用的消息类型 */
export const DIRECTORY_PICK_MESSAGE = 'magpiebridge:auth-result'

/** 授权页 / 选择器里显示的侧栏分组 */
const SIDEBAR_GROUP = ['myFiles', 'external', 'favorites', 'team']

type PickResult = { code?: number; msg?: string; data?: string[] } | undefined

// 宿主在「不答」时可能既不 resolve 也不 reject，统一加超时，超时后给出可读提示。
function withTimeout<T>(promise: Promise<T>, ms: number, message: string): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(message)), ms)
    promise.then(
      (value) => {
        clearTimeout(timer)
        resolve(value)
      },
      (err) => {
        clearTimeout(timer)
        reject(err)
      },
    )
  })
}

function errText(err: unknown, fallback: string): string {
  return err instanceof Error && err.message ? err.message : fallback
}

// 应用标识：网页授权页必须带 appName。平台通过 TRIM_APPNAME 注入给后端，由 /api/runtime 下发；
// 本地开发没有注入时退回包名。
let appNameCache: string | null = null

async function resolveAppName(): Promise<string> {
  if (appNameCache !== null) return appNameCache
  let name: string
  try {
    const r = await withTimeout(api.runtime(), 5_000, 'runtime timeout')
    name = (r?.appName || '').trim()
  } catch {
    name = ''
  }
  appNameCache = name || 'magpiebridge'
  return appNameCache
}

/** 飞牛 App < 1.38.0：同窗口跳到平台授权页，结果由设置页挂载时消费。 */
async function startFnosAppAuth(): Promise<void> {
  const appName = await resolveAppName()

  const state = randomId()
  rememberFnosAuthState(state)
  const url = buildFnosAuthURL({
    appName,
    redirectUri: fnosAuthReturnURL(),
    state,
    directory: true,
  })
  // 同窗口跳转：App 的 WebView 没有可靠的 window.open/opener，弹窗方案会静默失败。
  // 用 replace 而不是 assign，授权完成后 history 里不留一页已经用过的授权页。
  window.location.replace(url)
}

/**
 * 打开飞牛原生目录选择器。
 * 返回选中的目录；取消、不可用、或走了需要整页跳转的授权通路时返回 null。
 */
export async function pickDirectory(): Promise<string | null> {
  const toast = useToastStore()
  const { t } = useI18n()

  if (fnosAppNeedsWebDirectoryAuth()) {
    await startFnosAppAuth()
    return null
  }

  // 顶层浏览器：授权页要在点击的同一个任务里先开一个空白窗口——等到 await 之后再
  // window.open，浏览器会按弹窗拦截处理，表现就是「按钮点了没反应」。
  const topLevel = window.parent === window
  let authWindow: Window | null = null
  if (topLevel) {
    try {
      authWindow = window.open('about:blank', '_blank')
    } catch {
      authWindow = null
    }
  }

  const sdk = await trimAppReady()
  if (!sdk) {
    authWindow?.close()
    toast.show(t('directory_host_bridge_lost'), 'error', 5000)
    return null
  }

  try {
    if (sdk.isStandaloneWeb) {
      const appName = await resolveAppName()
      const url = await withTimeout(
        sdk.buildAppAuthUrl('pickUserFile', {
          appName,
          redirectUri: apiUrl('callback.html'),
          directory: true,
          sidebarGroup: SIDEBAR_GROUP,
        }),
        10_000,
        t('directory_auth_timeout'),
      )
      if (authWindow) {
        authWindow.location.replace(url)
      } else {
        // 预开窗被拦截时再试一次（有些浏览器会放行用户手势里的直接打开）
        authWindow = window.open(url, '_blank')
        if (!authWindow) {
          toast.show(t('directory_auth_popup_blocked'), 'error', 5000)
          return null
        }
      }
      toast.show(t('directory_open_window'), 'info', 4000)
      return null
    }

    // 桥接模式：顶层浏览器预开的空白窗口在这里用不上，先关掉，避免留下一个空白标签页。
    authWindow?.close()
    const result = (await withTimeout(
      sdk.pickUserFile({
        directory: true,
        title: t('directory_pick_title'),
        okText: t('directory_pick_ok'),
        sidebarGroup: SIDEBAR_GROUP,
      }),
      30_000,
      t('directory_pick_timeout'),
    )) as PickResult
    // 用户取消时没有数据，静默返回 null，不弹提示
    return result?.data?.[0] || null
  } catch (err) {
    authWindow?.close()
    toast.show(errText(err, t('common_op_failed')), 'error')
    return null
  }
}

/** 判断授权结果是否为「用户取消」 */
function isCancel(result: Pick<FnosAuthReturn, 'status' | 'error'> | null | undefined): boolean {
  return !!result && (result.status === 'cancel' || result.error === 'access_denied')
}

function notifyAuthResult(result: FnosAuthReturn | null | undefined): string | null {
  const toast = useToastStore()
  const { t } = useI18n()
  const path = result?.status === 'success' ? result.path[0] || null : null
  if (path) toast.show(t('directory_auth_success'), 'success')
  else if (isCancel(result)) toast.show(t('directory_auth_cancel'), 'info')
  else toast.show(t('directory_auth_failed'), 'error')
  return path
}

/**
 * 消费同窗口跳转带回来的授权结果（飞牛 App < 1.38.0 的通路）。
 * 在设置页挂载、且配置加载完之后调用一次；返回选中的目录，没有结果时返回 null。
 */
export function consumeFnosAuthReturn(): string | null {
  const toast = useToastStore()
  const { t } = useI18n()

  const result = readFnosAuthReturn()
  if (!result) return null

  const expected = takeFnosAuthState()
  stripFnosAuthReturn()

  // state 对不上说明不是本次点击发起的授权，不当作成功
  if (expected && result.state !== expected) {
    toast.show(t('directory_auth_failed'), 'error')
    return null
  }
  return notifyAuthResult(result)
}

/**
 * 用飞牛自带的文件管理器打开某个目录。
 * 顶层浏览器没有文件管理器宿主，直接提示；桥接未就绪时也给明确原因，
 * 而不是让按钮点了没反应。
 */
export async function openFileManager(path: string): Promise<void> {
  const toast = useToastStore()
  const { t } = useI18n()
  if (!path) return

  const sdk = await trimAppReady()
  if (!sdk) {
    toast.show(t('directory_host_bridge_lost'), 'error')
    return
  }
  if (sdk.isStandaloneWeb) {
    toast.show(t('directory_open_requires_app'), 'info', 5000)
    return
  }
  try {
    await withTimeout(sdk.openFileManager(path), 15_000, t('directory_open_timeout'))
  } catch (err) {
    toast.show(t('directory_open_failed', { msg: errText(err, t('common_op_failed')) }), 'error')
  }
}

/**
 * 订阅 callback.html 回传的结果（独立 Web 的弹窗通路）。
 * 返回取消订阅函数。
 */
export function onPickedFromCallback(handler: (path: string | null) => void): () => void {
  const onMessage = (event: MessageEvent) => {
    if (event.origin !== window.location.origin) return
    if (event.data?.type !== DIRECTORY_PICK_MESSAGE) return
    const result = event.data.result as FnosAuthReturn | null | undefined
    if (result?.method && result.method !== 'pickUserFile') return
    handler(notifyAuthResult(result))
  }
  window.addEventListener('message', onMessage)
  return () => window.removeEventListener('message', onMessage)
}
