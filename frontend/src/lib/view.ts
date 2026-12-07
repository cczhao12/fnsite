// 把 API 数据转成界面上显示的状态和文字。
import type { Certificate, Credential, Site } from '../api/types'
import { T } from '../i18n'
import { daysLeft } from './cert'

export type Dot = 'ok' | 'warn' | 'error' | 'pending' | 'off'

export interface StatusView {
  dot: Dot
  text: string
  sub?: string
  subTone?: 'warn' | 'error'
  /** 状态里带“去申请”入口 */
  apply?: boolean
}

export function hasHttps(s: Pick<Site, 'proto'>) {
  return s.proto === 'https'
}

export function siteStatus(s: Site): StatusView {
  const S = T.siteStatus
  if (!s.enabled) return { dot: 'off', text: S.off }
  for (const i of s.issues) {
    switch (i.code) {
      case 'port_busy':
        return { dot: 'error', text: S.bad, sub: S.portBusy(i.port) }
      case 'cert_pending':
        return { dot: 'pending', text: S.pending, sub: S.certPending }
      case 'no_cert':
        return { dot: 'error', text: S.bad, sub: S.noCert, apply: true }
      case 'cert_failed':
        return { dot: 'error', text: S.bad, sub: S.certFailed }
      case 'cert_expired':
        return { dot: 'error', text: S.bad, sub: S.certExpired }
    }
  }
  if (s.issues.some((i) => i.code === 'dir_denied')) return { dot: 'warn', text: S.dirDenied, sub: S.dirDeniedSub }
  const exp = s.issues.find((i) => i.code === 'cert_expiring')
  if (exp && exp.code === 'cert_expiring') return { dot: 'ok', text: S.ok, sub: S.certExpiring(exp.days), subTone: 'warn' }
  return { dot: 'ok', text: S.ok }
}

/** 站点是否算“有问题”（站点页的筛选、概览统计用）。 */
export function siteBad(s: Site): boolean {
  const v = siteStatus(s)
  return s.enabled && v.dot !== 'ok'
}

/** 站点的访问地址，例如 https://git.example.com 或 http://192.168.1.10:8080 */
export function siteAddr(s: Pick<Site, 'proto' | 'host' | 'port'>): string {
  const host = s.host.includes(':') ? `[${s.host}]` : s.host
  const def = s.proto === 'https' ? 443 : 80
  return `${s.proto}://${host}${s.port === def ? '' : ':' + s.port}`
}

export function siteUrl(s: Site): string {
  return siteAddr(s) + '/'
}

/** full：失败原因给全文（手机卡片里有地方放），默认截短。 */
export function certStatus(c: Certificate, full = false): StatusView {
  const st = T.certState[c.state]
  switch (c.state) {
    case 'ok':
      return { dot: 'ok', text: st }
    case 'pending':
      return { dot: 'pending', text: st, sub: c.progress ? T.certs.progress(c.progress.step) : undefined }
    case 'failed':
      return { dot: 'error', text: st, sub: c.error ? (full ? c.error : shortErr(c.error)) + (c.next_retry_at ? ' · ' + T.certs.retryAt(relFuture(c.next_retry_at)) : '') : undefined }
    case 'expiring':
      return { dot: 'warn', text: st }
    case 'expired':
      return { dot: 'error', text: st }
  }
}

function shortErr(e: string): string {
  return e.length > 28 ? e.slice(0, 28) + '…' : e
}

export function caName(c: Certificate): string {
  if (c.source === 'upload') return T.certs.sourceUpload
  if (c.source === 'self') return T.certs.sourceSelf
  return T.certs.ca(c.ca ?? 'letsencrypt')
}

export function certSourceSub(c: Certificate, creds: Map<string, Credential>, providerName: (id: string) => string): string {
  if (c.source === 'upload') return c.issuer ?? ''
  if (c.source === 'self') return T.certs.localCA
  const cr = c.credential_id ? creds.get(c.credential_id) : undefined
  return cr ? `${providerName(cr.provider)} · ${cr.name}` : ''
}

export function expireText(c: Certificate): { main: string; sub?: string; warn?: boolean } {
  if (!c.not_after) return { main: T.common.none }
  const d = daysLeft(c.not_after)!
  const main = fmtDate(c.not_after)
  if (d < 0) return { main, sub: T.certs.expiredDays(-d), warn: true }
  if (c.source === 'upload') return { main, sub: T.certs.leftManual(d), warn: d <= 30 }
  return { main, sub: T.certs.leftAuto(d) }
}

export function fmtDate(iso: string): string {
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

export function fmtTime(iso: string): string {
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

/** 概览“最近动态”的短时间：今天显示 HH:mm，昨天显示“昨天”，更早显示 MM-DD。 */
export function fmtShort(iso: string): string {
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  const today = new Date()
  const y = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)
  if (d.toDateString() === today.toDateString()) return `${p(d.getHours())}:${p(d.getMinutes())}`
  if (d.toDateString() === y.toDateString()) return T.time.yesterday
  return `${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

/** 时刻 HH:mm。 */
export function fmtHM(iso: string): string {
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getHours())}:${p(d.getMinutes())}`
}

/** 日志按天分组的标题：今天、昨天、MM-DD，不是今年的带年份。 */
export function fmtDay(iso: string): string {
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  const today = new Date()
  const y = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)
  if (d.toDateString() === today.toDateString()) return T.time.today
  if (d.toDateString() === y.toDateString()) return T.time.yesterday
  const md = `${p(d.getMonth() + 1)}-${p(d.getDate())}`
  return d.getFullYear() === today.getFullYear() ? md : `${d.getFullYear()}-${md}`
}

function relFuture(iso: string): string {
  const m = Math.max(1, Math.round((Date.parse(iso) - Date.now()) / 60000))
  return T.time.inMinutes(m)
}

/** 非机密字段打码显示，例如 LTAI••••9f2c。 */
export function maskKey(v: string): string {
  if (!v) return ''
  if (v.length <= 8) return v.slice(0, 2) + '••••'
  return v.slice(0, 4) + '••••' + v.slice(-4)
}
