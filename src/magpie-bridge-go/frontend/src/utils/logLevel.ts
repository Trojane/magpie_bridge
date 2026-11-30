// 日志行的级别归类。
//
// 后端在 SSE 里下发的是纯文本快照（便于导出与人工阅读），级别只能在这里还原：
// - 控制台自己的行：`[MagpieConsole] 2026/11/30 09:40:15 [INFO] 消息`
// - magpie 的行：tailMagpieLog 加了 `[Magpie] ` 前缀但没有级别标记，只能按关键词猜
//
// 关键词与顺序必须与 backend/logging.go 的 classifyMagpieLine 保持一致，
// 否则同一条日志在「日志页」和「导出文件」里会是两种颜色。

export type LogLevel = 'info' | 'warn' | 'error'
export type LogCat = 'console' | 'magpie'

export interface LogLine {
  text: string
  level: LogLevel
  cat: LogCat
}

const CONSOLE_PREFIX = '[MagpieConsole]'

// 先判 WARN 再判 ERROR：像
//   masking: ... (stopped waiting for the local masking model: context deadline exceeded)
// 这种自带兜底的降级信息，字面上有 deadline exceeded，实际只是 WARN。
const WARN_WORDS = ['stopped waiting', 'fell back', 'falling back', 'warn', 'retry', 'timeout', '429', 'rate limit']
const ERROR_WORDS = ['panic', 'fatal', ' failed', 'error', 'unauthorized', 'deadline exceeded']

export function levelOf(text: string): LogLevel {
  const m = /\[(INFO|WARN|ERROR)\]/.exec(text)
  if (m) return m[1].toLowerCase() as LogLevel
  const low = text.toLowerCase()
  if (WARN_WORDS.some((w) => low.includes(w))) return 'warn'
  if (ERROR_WORDS.some((w) => low.includes(w))) return 'error'
  return 'info'
}

export function catOf(text: string): LogCat {
  return text.startsWith(CONSOLE_PREFIX) ? 'console' : 'magpie'
}

/** 把整份快照切成行，跳过空行。 */
export function toLines(raw: string): LogLine[] {
  if (!raw) return []
  const out: LogLine[] = []
  for (const text of raw.split('\n')) {
    if (!text.trim()) continue
    out.push({ text, level: levelOf(text), cat: catOf(text) })
  }
  return out
}
