import { describe, expect, it } from 'vitest'
import { catOf, levelOf, toLines } from './logLevel'

describe('levelOf', () => {
  it('信任控制台日志里自带的级别标记', () => {
    expect(levelOf('[MagpieConsole] 2026/11/30 09:40:15 [INFO] 已监听')).toBe('info')
    expect(levelOf('[MagpieConsole] 2026/11/30 09:40:15 [WARN] 慢')).toBe('warn')
    expect(levelOf('[MagpieConsole] 2026/11/30 09:40:15 [ERROR] 失败')).toBe('error')
  })

  it('magpie 日志按关键词猜级别', () => {
    expect(levelOf('[Magpie] 2026/11/30 09:40:15 plugin loaded')).toBe('info')
    expect(levelOf('[Magpie] 2026/11/30 09:40:15 retry after 429')).toBe('warn')
    expect(levelOf('[Magpie] 2026/11/30 09:40:15 upstream failed')).toBe('error')
  })

  it('先判 WARN 再判 ERROR：自带兜底的降级信息不算错误', () => {
    const line =
      "[Magpie] 2026/11/30 09:30:48 masking: the local model read 36 of a request's 54 texts in 2s " +
      '(stopped waiting for the local masking model: context deadline exceeded)'
    expect(levelOf(line)).toBe('warn')
  })

  it('真的超时（没有 stopped waiting）仍然算错误', () => {
    expect(levelOf('[Magpie] request failed: context deadline exceeded')).toBe('error')
  })
})

describe('catOf', () => {
  it('按行首前缀区分来源', () => {
    expect(catOf('[MagpieConsole] 2026/11/30 09:40:15 [INFO] x')).toBe('console')
    expect(catOf('[Magpie] 2026/11/30 09:40:15 x')).toBe('magpie')
    expect(catOf('raw subprocess output')).toBe('magpie')
  })
})

describe('toLines', () => {
  it('跳过空行', () => {
    const raw = '[MagpieConsole] a\n\n[Magpie] b\n'
    expect(toLines(raw).map((l) => l.text)).toEqual(['[MagpieConsole] a', '[Magpie] b'])
  })

  it('空输入返回空数组', () => {
    expect(toLines('')).toEqual([])
  })
})
