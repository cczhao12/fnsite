// 证书匹配规则（和后端 caddycfg/certs.go 一致）：
// 完全匹配优先于泛域名；泛域名只匹配一级；同一级取到期最晚的。
import type { Certificate } from '../api/types'

/** 0 完全匹配，1 泛域名，-1 不覆盖。 */
export function coverLevel(name: string, host: string): number {
  const n = name.toLowerCase()
  const h = host.toLowerCase()
  if (n === h) return 0
  if (n.startsWith('*.')) {
    const dot = h.indexOf('.')
    if (dot > 0 && h.slice(dot + 1) === n.slice(2)) return 1
  }
  return -1
}

export function certCovers(c: Certificate, host: string): boolean {
  return c.names.some((n) => coverLevel(n, host) >= 0)
}

/** 能用于握手的证书（已签发且没过期）。 */
export function usable(c: Certificate): boolean {
  return (c.state === 'ok' || c.state === 'expiring') && !!c.not_after
}

function bestLevel(c: Certificate, host: string): number {
  let best = -1
  for (const n of c.names) {
    const lv = coverLevel(n, host)
    if (lv >= 0 && (best < 0 || lv < best)) best = lv
  }
  return best
}

/** 按“自动”规则选出的证书；没有可用的返回 undefined。 */
export function pickAuto(certs: Certificate[], host: string): Certificate | undefined {
  let pick: Certificate | undefined
  let pickLv = 99
  for (const c of certs) {
    if (!usable(c)) continue
    const lv = bestLevel(c, host)
    if (lv < 0) continue
    if (lv < pickLv || (lv === pickLv && pick && c.not_after! > pick.not_after!)) {
      pick = c
      pickLv = lv
    }
  }
  return pick
}

/** 能覆盖这个主机的证书（含还没签发好的），供“指定”下拉使用。 */
export function covering(certs: Certificate[], host: string): Certificate[] {
  return certs.filter((c) => certCovers(c, host))
}

export function daysLeft(iso: string | undefined, now = Date.now()): number | undefined {
  if (!iso) return undefined
  return Math.floor((Date.parse(iso) - now) / 86400000)
}
