// 随机 id：用于目录授权时生成 state（同窗口跳转回来后校验确实是这一次发起的授权）
//
// 不直接用 crypto.randomUUID()：它是**仅安全上下文可用**的 API，通过局域网 HTTP
// 地址访问飞牛时它是 undefined，直接调用会抛 TypeError。getRandomValues 不受此限制，
// 手工拼一个 v4 UUID 即可。
export function randomId(): string {
  const c = globalThis.crypto

  if (c && typeof c.randomUUID === 'function') return c.randomUUID()

  if (c && typeof c.getRandomValues === 'function') {
    const b = c.getRandomValues(new Uint8Array(16))
    b[6] = (b[6] & 0x0f) | 0x40 // version 4
    b[8] = (b[8] & 0x3f) | 0x80 // variant 10
    const hex = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
    return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
  }

  // Web Crypto 完全不可用：这里只要求唯一，不要求不可预测
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}
