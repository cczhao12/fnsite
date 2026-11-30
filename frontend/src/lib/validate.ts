// 站点校验：只限制技术上做不到的（设计文档 7.4）。返回 i18n 的错误文字，空表示通过。
import type { Proto, Site, SiteInput } from '../api/types'
import { T } from '../i18n'

const ipv4 = /^(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}$/
const label = /^(?!-)[a-z0-9-]{1,63}(?<!-)$/i

export function isIP(s: string): boolean {
  if (ipv4.test(s)) return true
  // IPv6：交给 URL 解析器判断
  if (s.includes(':')) {
    try {
      new URL(`http://[${s}]/`)
      return true
    } catch {
      return false
    }
  }
  return false
}

export function isDomain(s: string): boolean {
  if (s.length > 253 || !s.includes('.')) return false
  return s.split('.').every((p) => label.test(p))
}

/** 证书名：域名、泛域名（*.x.y）或 IP。 */
export function certNameError(s: string): string {
  if (s.startsWith('*.')) return isDomain(s.slice(2)) ? '' : T.v.certName(s)
  return isDomain(s) || isIP(s) ? '' : T.v.certName(s)
}

export function hostError(host: string): string {
  if (!host) return T.v.hostRequired
  if (host.startsWith('*')) return T.v.hostWildcard
  if (!isDomain(host) && !isIP(host)) return T.v.hostInvalid
  return ''
}

/** 后端主机：域名、IP，或者单个主机名（localhost、容器名等）。 */
export function upstreamHostError(h: string): string {
  if (!h) return T.v.upstreamRequired
  if (isIP(h) || isDomain(h) || label.test(h)) return ''
  return T.v.upstreamHost
}

const forbiddenDirs = ['/', '/usr', '/etc', '/proc', '/sys', '/dev', '/boot']

export function dirError(d: string): string {
  if (!d) return T.v.dirRequired
  if (!d.startsWith('/')) return T.v.dirAbsolute
  const clean = d.replace(/\/+$/, '') || '/'
  if (forbiddenDirs.some((f) => clean === f || (f !== '/' && clean.startsWith(f + '/')))) return T.v.dirSystem
  if (clean.split('/').some((p) => p === '@appdata' || p === '@appcenter' || p === '@appmeta' || p === '..')) return T.v.dirSystem
  return ''
}

export function portError(p: number): string {
  return Number.isInteger(p) && p >= 1 && p <= 65535 ? '' : T.v.portRange
}

/** HTTP 跳转另外占用的 HTTP 端口：443 的站点是 80；其他端口用的是同一端口，不另占。 */
export function redirectFromPort(s: Pick<Site, 'proto' | 'port' | 'redirect'>): number {
  return s.proto === 'https' && s.redirect && s.port === 443 ? 80 : 0
}

export function sitePorts(s: Pick<Site, 'proto' | 'port' | 'redirect'>): { proto: Proto; port: number }[] {
  const out: { proto: Proto; port: number }[] = [{ proto: s.proto, port: s.port }]
  const r = redirectFromPort(s)
  if (r) out.push({ proto: 'http', port: r })
  return out
}

/** 端口相关的错误：范围、跳转端口、和其他站点冲突（一个端口只能做一种协议；同端口同域名只能有一个）。 */
export function portErrors(site: SiteInput, all: Site[]): string[] {
  const errs: string[] = []
  if (portError(site.port)) errs.push(T.v.portRange)
  if (errs.length) return errs
  for (const o of all) {
    if (o.id === site.id) continue
    for (const mine of sitePorts(site)) {
      for (const theirs of sitePorts(o)) {
        if (mine.port !== theirs.port) continue
        if (mine.proto !== theirs.proto) errs.push(T.v.portProto(mine.port, theirs.proto, o.host))
        else if (o.host.toLowerCase() === site.host.toLowerCase()) errs.push(T.v.hostPortDup(site.host, mine.port))
      }
    }
  }
  return [...new Set(errs)]
}
