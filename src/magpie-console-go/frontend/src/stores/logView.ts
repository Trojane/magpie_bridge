import { defineStore } from 'pinia'
import { ref } from 'vue'

// 「清除」只影响当前视图，但要跨页面切换、跨刷新保留：
// 记住已隐藏到的位置（字符下标），新日志追加在它后面自然可见。
// 存在 sessionStorage 而不是内存里 —— 用户切到别的页签再回来、甚至刷新，
// 都不应该把刚清掉的几千行日志重新灌回来。
const KEY = 'log-view-cleared-at'

function readClearedAt(): number {
  try {
    const raw = sessionStorage.getItem(KEY)
    const n = raw ? Number(raw) : 0
    return Number.isFinite(n) && n > 0 ? n : 0
  } catch {
    return 0
  }
}

export const useLogViewStore = defineStore('logView', () => {
  // 已隐藏内容的长度（字符数）。0 表示没有清除过。
  const clearedAt = ref<number>(readClearedAt())

  function setClearedAt(n: number) {
    clearedAt.value = n
    try {
      if (n > 0) sessionStorage.setItem(KEY, String(n))
      else sessionStorage.removeItem(KEY)
    } catch {
      /* 隐私模式：仅本次会话生效 */
    }
  }

  function clearAt(currentLength: number) {
    setClearedAt(currentLength)
  }

  function showAll() {
    setClearedAt(0)
  }

  return { clearedAt, clearAt, showAll }
})
