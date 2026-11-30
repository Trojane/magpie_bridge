// trimApp.ts —— 飞牛 SDK（@trimjs/web-app）的加载 + 握手等待封装
//
// 为什么握手要在**页面加载时**做，而不是等点「选择目录」再做：
// 飞牛桌面把应用嵌在 iframe 里时，宿主与 SDK 用 postmate 建连，宿主那侧的监听只保留 60 秒；
// 过了这个窗口再发 SYN 没有任何应答。SDK 内部在宿主无应答时既不 resolve 也不 reject，
// ready() / pickUserFile() 会永远 pending，表现就是「按钮点了没反应」。
//
// 做法：
//   1) 页面加载时（main.ts）调 primeTrimApp()，先把握手发出去；
//   2) 全局只有一个实例，重复 new 只会打断前一次初始化；
//   3) 真正要调用时用 trimAppReady() 等「就绪」，带超时：等不到就返回 null，由调用方提示用户
//      回桌面重开应用窗口，而不是让按钮一直没反应。

import type { TrimApp } from '@trimjs/web-app'

type TrimAppModule = typeof import('@trimjs/web-app')

// 宿主应答时 SDK 要先做一次本地探测（约 1.5s）再做一次广播探测（最多 5s）；
// 10 秒足够覆盖这两段，正常加载时 ready() 的耗时通常 <100ms。
const READY_TIMEOUT_MS = 10_000

let instance: TrimApp | null = null
let modulePromise: Promise<TrimAppModule> | null = null

function loadSdk(): Promise<TrimAppModule> {
  // 模块只加载一次；加载失败时清掉缓存，下次调用会重试。
  modulePromise ??= import('@trimjs/web-app').catch((e) => {
    modulePromise = null
    throw e
  })
  return modulePromise
}

function createInstance(mod: TrimAppModule): TrimApp {
  if (!instance) instance = new mod.TrimApp()
  return instance
}

/** 页面加载时调用：提前握手，赶在宿主 60 秒的握手窗口关闭之前。 */
export function primeTrimApp(): void {
  void loadSdk()
    .then(createInstance)
    .catch((e) => console.warn('[trimApp] SDK load failed', e))
}

/**
 * 等待宿主桥接就绪。
 * 超时、SDK 加载失败或宿主无应答时返回 null，调用方据此提示用户。
 */
export async function trimAppReady(timeoutMs = READY_TIMEOUT_MS): Promise<TrimApp | null> {
  let sdk: TrimApp
  try {
    sdk = createInstance(await loadSdk())
  } catch (e) {
    console.warn('[trimApp] SDK load failed', e)
    return null
  }

  let timer: ReturnType<typeof setTimeout> | null = null
  const timeout = new Promise<null>((resolve) => {
    timer = setTimeout(() => {
      console.warn('[trimApp] host bridge not ready within', timeoutMs, 'ms')
      resolve(null)
    }, timeoutMs)
  })
  const ready = sdk.ready().then(
    () => sdk,
    (e) => {
      console.warn('[trimApp] host bridge handshake failed', e)
      return null
    },
  )
  try {
    return await Promise.race([ready, timeout])
  } finally {
    if (timer) clearTimeout(timer)
  }
}
