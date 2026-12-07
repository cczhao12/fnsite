// 内存里的 mock 后端，界面开发用。地址栏加 ?mock=empty 从空数据开始。
import { httpApi } from './http'
import { certCovers, daysLeft, pickAuto, usable } from '../lib/cert'
import { sitePorts } from '../lib/validate'
import type {
  Api,
  Certificate,
  ClientCert,
  CertInput,
  Credential,
  CredentialInput,
  LogEntry,
  Provider,
  ServiceStatus,
  Settings,
  Site,
  SiteInput,
  SiteIssue,
} from './types'

const providers: Provider[] = [
  {
    id: 'alidns',
    name: '阿里云',
    fields: [
      { key: 'access_key_id', label: 'AccessKey ID', secret: false, required: true },
      { key: 'access_key_secret', label: 'AccessKey Secret', secret: true, required: true },
    ],
  },
  {
    id: 'tencentcloud',
    name: '腾讯云 / DNSPod',
    fields: [
      { key: 'secret_id', label: 'SecretId', secret: false, required: true },
      { key: 'secret_key', label: 'SecretKey', secret: true, required: true },
    ],
  },
  {
    id: 'cloudflare',
    name: 'Cloudflare',
    fields: [{ key: 'api_token', label: 'API Token', secret: true, required: true }],
  },
]

const DAY = 86400000
const now = () => Date.now()
const iso = (ms: number) => new Date(ms).toISOString()
const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v))
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))
let seq = 100
const newId = (p: string) => `${p}${++seq}`

// 静态目录里“应用没有读权限”的目录（模拟）
const deniedDirs = new Set(['/vol1/www/home'])
// 测试会失败的凭据（模拟权限不足）
const badCreds = new Set<string>()

interface DB {
  settings: Settings
  creds: Credential[]
  certs: Certificate[]
  clients: ClientCert[]
  sites: Site[]
  logs: LogEntry[]
}

function site(p: Partial<Site> & Pick<Site, 'id' | 'host'>): Site {
  return {
    name: '',
    proto: 'https',
    port: 443,
    redirect: false,
    kind: 'proxy',
    upstream: '',
    dir: '',
    browse: false,
    hsts: false,
    cert_id: '',
    enabled: true,
    issues: [],
    ...p,
  }
}

function seed(): DB {
  const t = now()
  badCreds.add('cr2')
  return {
    settings: { default_http_port: 80, default_https_port: 443, resolvers: ['223.5.5.5', '119.29.29.29', '1.1.1.1', '8.8.8.8'], acme_email: '' },
    creds: [
      { id: 'cr1', name: '个人', provider: 'alidns', values: { access_key_id: 'LTAI5tQ7mXk2b8Hc9f2c', access_key_secret: 'mockSecretXk2b8Hc9f2cQ7mLTAI5t' }, last_test: { ok: true, message: '', at: iso(t - 3600000) }, used_by: [] },
      { id: 'cr2', name: '工作室', provider: 'cloudflare', values: { api_token: 'mock-cloudflare-token-0000' }, last_test: { ok: false, message: '缺少 Zone.DNS 编辑权限', at: iso(t - 2 * 3600000) }, used_by: [] },
      { id: 'cr3', name: '腾讯云', provider: 'tencentcloud', values: { secret_id: 'AKIDz8krbsJ5yKBZQpn74WFkmLPx3a71e', secret_key: 'mockTencentSecretKey71e' }, last_test: { ok: true, message: '', at: iso(t - 5 * 3600000) }, used_by: [] },
    ],
    certs: [
      { id: 'c1', source: 'acme', names: ['*.example.com', 'example.com'], state: 'ok', not_before: iso(t), not_after: iso(t + 90 * DAY), credential_id: 'cr1', ca: 'letsencrypt', sites: [] },
      { id: 'c2', source: 'acme', names: ['git.example.com'], state: 'ok', not_before: iso(t + 2 * DAY), not_after: iso(t + 92 * DAY), credential_id: 'cr1', ca: 'letsencrypt', sites: [] },
      { id: 'c3', source: 'acme', names: ['*.example.net', 'example.net'], state: 'failed', credential_id: 'cr2', ca: 'letsencrypt', error: '添加 DNS 记录被拒绝：403 Forbidden（Authentication error）', next_retry_at: iso(t + 10 * 60000), sites: [] },
      { id: 'c4', source: 'acme', names: ['home.lab.example.org'], state: 'pending', credential_id: 'cr3', ca: 'letsencrypt', progress: { step: 3, since: iso(t - 40000) }, sites: [] },
      { id: 'c5', source: 'upload', names: ['shop.example.com'], state: 'ok', not_before: iso(t + 21 * DAY - 365 * DAY), not_after: iso(t + 21 * DAY), issuer: 'GlobalSign', sites: [] },
      { id: 'c6', source: 'self', names: ['nas.lan', '*.nas.lan', '192.168.1.10'], state: 'ok', not_before: iso(t + 7 * DAY - 30 * DAY), not_after: iso(t + 7 * DAY), sites: [] },
    ],
    clients: [
      { id: 'k1', name: '我的 iPhone', state: 'ok', issued_at: iso(t - 2 * DAY), not_after: iso(t + 363 * DAY), forever: false, sites: [] },
      { id: 'k2', name: '办公室电脑', state: 'ok', issued_at: iso(t - 14 * DAY), not_after: '9999-12-31T23:59:59Z', forever: true, sites: ['s1'] },
      { id: 'k3', name: '家里的 iPad', state: 'ok', issued_at: iso(t - 345 * DAY), not_after: iso(t + 20 * DAY), forever: false, sites: ['s9'] },
      { id: 'k4', name: '旧手机', state: 'revoked', issued_at: iso(t - 300 * DAY), not_after: iso(t + 65 * DAY), forever: false, revoked_at: iso(t - 30 * DAY), sites: [] },
    ],
    sites: [
      site({ id: 's1', name: 'Gitea', host: 'git.example.com', upstream: 'http://127.0.0.1:3000', redirect: true, mtls: true }),
      site({ id: 's2', name: '相册', host: 'photos.example.com', port: 8443, upstream: 'http://192.168.1.20:2342', mtls: true }),
      site({ id: 's3', name: 'yum / apt 源', host: 'mirror.example.com', kind: 'dir', dir: '/vol1/www/mirror', browse: true, redirect: true }),
      site({ id: 's4', name: '主页', host: 'example.com', kind: 'dir', dir: '/vol1/www/home' }),
      site({ id: 's5', host: 'shop.example.com', upstream: 'http://192.168.1.40:8080' }),
      site({ id: 's6', host: 'wiki.example.net', upstream: 'http://127.0.0.1:8090' }),
      site({ id: 's7', name: '下载站', host: '192.168.1.10', proto: 'http', port: 8080, kind: 'dir', dir: '/vol2/downloads', browse: true }),
      site({ id: 's8', host: 'test.example.io', upstream: 'http://127.0.0.1:9000' }),
      site({ id: 's9', name: 'Home Assistant', host: 'home.lab.example.org', upstream: 'http://192.168.1.30:8123', mtls: true }),
      site({ id: 's10', name: '内网入口', host: 'nas.lan', upstream: 'https://127.0.0.1:5667', mtls: true }),
      site({ id: 's11', name: '旧博客', host: 'old.example.com', proto: 'http', port: 80, upstream: 'http://127.0.0.1:2368', enabled: false }),
    ],
    logs: [
      { time: iso(t - 30 * 60000), level: 'info', category: 'export', message: '管理员 admin 导出了证书 *.example.com（含私钥）' },
      { time: iso(t - 53 * 60000), level: 'error', category: 'cert', message: '*.example.net 签发失败：添加 DNS 记录被拒绝（403 Forbidden）' },
      { time: iso(t - 65 * 60000), level: 'info', category: 'config', message: 'admin 新增站点 photos.example.com' },
      { time: iso(t - 153 * 60000), level: 'warn', category: 'config', message: '站点 example.com 的目录 /vol1/www/home 无读权限' },
      { time: iso(t - 26 * 3600000), level: 'info', category: 'cert', message: '*.example.com 已续期，新到期时间 ' + iso(t + 90 * DAY).slice(0, 10) },
      { time: iso(t - 3 * DAY - 4 * 3600000), level: 'info', category: 'service', message: '服务已启动，监听 80、443、8080、8443' },
    ],
  }
}

function emptyDB(): DB {
  return {
    settings: { default_http_port: 80, default_https_port: 443, resolvers: ['223.5.5.5', '119.29.29.29', '1.1.1.1', '8.8.8.8'], acme_email: '' },
    creds: [],
    certs: [],
    clients: [],
    sites: [],
    logs: [{ time: iso(now() - 120000), level: 'info', category: 'service', message: '服务已启动' }],
  }
}

const db: DB = new URLSearchParams(location.search).get('mock') === 'empty' ? emptyDB() : seed()

function log(level: LogEntry['level'], category: LogEntry['category'], message: string) {
  db.logs.unshift({ time: iso(now()), level, category, message })
}

function refreshCertStates() {
  for (const c of db.certs) {
    if (!c.not_after || c.state === 'pending' || c.state === 'failed') continue
    const d = daysLeft(c.not_after)!
    if (d < 0) c.state = 'expired'
    else if (c.source === 'upload' && d <= 30) c.state = 'expiring'
    else c.state = 'ok'
  }
}

function effectiveCert(s: Site): Certificate | undefined {
  if (s.cert_id) {
    const c = db.certs.find((x) => x.id === s.cert_id)
    if (c && usable(c)) return c
  }
  return pickAuto(db.certs, s.host)
}

function computeIssues(s: Site): SiteIssue[] {
  if (!s.enabled) return []
  const out: SiteIssue[] = []
  if (s.kind === 'dir' && deniedDirs.has(s.dir.replace(/\/+$/, ''))) out.push({ code: 'dir_denied' })
  if (s.proto === 'https') {
    const c = effectiveCert(s)
    if (c) {
      if (c.state === 'expiring') out.push({ code: 'cert_expiring', days: daysLeft(c.not_after)! })
    } else {
      const cands = s.cert_id ? db.certs.filter((x) => x.id === s.cert_id) : db.certs.filter((x) => certCovers(x, s.host))
      if (cands.some((x) => x.state === 'pending')) out.push({ code: 'cert_pending' })
      else if (cands.some((x) => x.state === 'failed')) out.push({ code: 'cert_failed' })
      else if (cands.some((x) => x.state === 'expired')) out.push({ code: 'cert_expired' })
      else out.push({ code: 'no_cert' })
    }
  }
  return out
}

function recompute() {
  refreshCertStates()
  for (const c of db.certs) c.sites = []
  for (const s of db.sites) {
    s.issues = computeIssues(s)
    if (!s.enabled || s.proto !== 'https') continue
    const c = effectiveCert(s)
    if (c) c.sites.push(s.id)
  }
  for (const cr of db.creds) cr.used_by = db.certs.filter((c) => c.credential_id === cr.id).map((c) => c.id)
}

function ports(): number[] {
  const set = new Set<number>()
  for (const s of db.sites) if (s.enabled) for (const l of sitePorts(s)) set.add(l.port)
  return [...set].sort((a, b) => a - b)
}

function simulateIssue(c: Certificate) {
  c.state = 'pending'
  c.error = undefined
  c.next_retry_at = undefined
  c.progress = { step: 1, since: iso(now()) }
  recompute()
  const fail = c.credential_id && badCreds.has(c.credential_id)
  const advance = (step: 1 | 2 | 3 | 4, delay: number, then?: () => void) =>
    setTimeout(() => {
      if (!db.certs.includes(c)) return
      c.progress = { step, since: iso(now()) }
      then?.()
    }, delay)
  advance(2, 1500, () => {
    if (fail) {
      c.state = 'failed'
      c.progress = undefined
      c.error = '添加 DNS 记录被拒绝：403 Forbidden（Authentication error）'
      c.next_retry_at = iso(now() + 10 * 60000)
      log('error', 'cert', `${c.names[0]} 签发失败：添加 DNS 记录被拒绝（403 Forbidden）`)
      recompute()
      return
    }
    advance(3, 2000, () =>
      advance(4, 6000, () =>
        setTimeout(() => {
          if (!db.certs.includes(c)) return
          c.state = 'ok'
          c.progress = undefined
          c.not_before = iso(now())
          c.not_after = iso(now() + 90 * DAY)
          log('info', 'cert', `${c.names[0]} 已签发，到期时间 ${c.not_after.slice(0, 10)}`)
          recompute()
        }, 2000),
      ),
    )
  })
}

// 种子数据里“申请中”的那张，打开页面后一会儿完成
for (const c of db.certs) if (c.state === 'pending') setTimeout(() => simulateIssue(c), 4000)
recompute()

function credView(c: Credential): Credential {
  return clone(c)
}

async function delay<T>(v: () => T, ms = 150): Promise<T> {
  await sleep(ms)
  return clone(v())
}

function fail(msg: string): never {
  throw new Error(msg)
}

export const mockApi: Api = {
  status: () => delay((): ServiceStatus => ({ running: true, ports: ports() })),
  // 版本号不 mock：本地开发没有后端时显示 dev
  version: () => httpApi.version().catch(() => ({ version: 'dev', built: new Date().toISOString() })),

  listSites: () => delay(() => db.sites),
  saveSite: (input: SiteInput) =>
    delay(() => {
      const isNew = !input.id
      let s = db.sites.find((x) => x.id === input.id)
      if (!s) {
        s = site({ ...input, id: newId('s') })
        db.sites.push(s)
      } else Object.assign(s, input)
      log('info', 'config', `admin ${isNew ? '新增' : '修改'}站点 ${s.host}`)
      recompute()
      return s
    }, 300),
  setSiteEnabled: (id, enabled) =>
    delay(() => {
      const s = db.sites.find((x) => x.id === id) ?? fail('站点不存在')
      s.enabled = enabled
      log('info', 'config', `admin ${enabled ? '启用' : '停用'}站点 ${s.host}`)
      recompute()
      return s
    }),
  deleteSite: (id) =>
    delay(() => {
      const s = db.sites.find((x) => x.id === id) ?? fail('站点不存在')
      db.sites = db.sites.filter((x) => x !== s)
      log('info', 'config', `admin 删除站点 ${s.host}`)
      recompute()
    }),

  listCerts: () => delay(() => (recompute(), db.certs)),
  createCert: (input: CertInput) =>
    delay(() => {
      let c: Certificate
      if (input.source === 'acme') {
        c = { id: newId('c'), source: 'acme', names: input.names, credential_id: input.credential_id, ca: 'letsencrypt', state: 'pending', sites: [] }
        db.certs.push(c)
        log('info', 'cert', `admin 开始申请证书 ${input.names.join(', ')}`)
        simulateIssue(c)
      } else if (input.source === 'upload') {
        if (!input.cert_pem.includes('BEGIN CERTIFICATE')) fail('证书不是 PEM 格式')
        if (!input.key_pem.includes('PRIVATE KEY')) fail('私钥不是 PEM 格式')
        c = { id: newId('c'), source: 'upload', names: ['upload.example.com'], issuer: 'Example CA', state: 'ok', not_after: iso(now() + 200 * DAY), sites: [] }
        db.certs.push(c)
        log('info', 'cert', `admin 导入证书 ${c.names.join(', ')}`)
      } else {
        c = { id: newId('c'), source: 'self', names: input.names, state: 'ok', not_after: iso(now() + 7 * DAY), sites: [] }
        db.certs.push(c)
        log('info', 'cert', `admin 创建自签证书 ${c.names.join(', ')}`)
      }
      recompute()
      return c
    }, 400),
  renewCert: (id) =>
    delay(() => {
      const c = db.certs.find((x) => x.id === id) ?? fail('证书不存在')
      if (c.source === 'upload') fail('导入的证书不能续期')
      log('info', 'cert', `admin 手动续期证书 ${c.names[0]}`)
      if (c.source === 'acme') simulateIssue(c)
      else c.not_after = iso(now() + 7 * DAY)
      recompute()
      return c
    }),
  deleteCert: (id) =>
    delay(() => {
      const c = db.certs.find((x) => x.id === id) ?? fail('证书不存在')
      db.certs = db.certs.filter((x) => x !== c)
      for (const s of db.sites) if (s.cert_id === id) s.cert_id = ''
      log('info', 'cert', `admin 删除证书 ${c.names.join(', ')}`)
      recompute()
    }),
  setCertShare: (id, share) =>
    delay(() => {
      const c = db.certs.find((x) => x.id === id) ?? fail('证书不存在')
      c.share = share
      c.share_dirs = share && c.not_after ? c.names.map((n) => n.replace('*.', 'wildcard_.')) : []
      c.share_root = '/vol1/@appshare/sitestation/certs'
      log('info', 'cert', `admin ${share ? '在应用文件里提供' : '不再在应用文件里提供'}证书 ${c.names.join(', ')}`)
      return c
    }),
  exportCert: async (id) => {
    await sleep(300)
    const c = db.certs.find((x) => x.id === id) ?? fail('证书不存在')
    log('info', 'export', `管理员 admin 导出了证书 ${c.names[0]}（含私钥）`)
    return new Blob(['mock export'], { type: 'application/zip' })
  },
  rootCAUrl: () => 'data:application/x-x509-ca-cert,mock-root-ca',

  listClients: () => delay(() => db.clients),
  issueClient: (name, years, sites) =>
    delay(() => {
      const t = now()
      const end = new Date(t)
      end.setFullYear(end.getFullYear() + years)
      const client: ClientCert = { id: newId('k'), name, state: 'ok', issued_at: iso(t), not_after: years ? end.toISOString() : '9999-12-31T23:59:59Z', forever: !years, sites }
      db.clients.unshift(client)
      log('info', 'cert', `admin 签发客户端证书“${name}”（${years ? years + ' 年' : '永久'}）`)
      return { client, p12: btoa('mock p12'), password: 'k7Qm-2xPa-9wZt-H4nd' }
    }),
  setClientSites: (id, sites) =>
    delay(() => {
      const c = db.clients.find((x) => x.id === id) ?? fail('客户端证书不存在')
      c.sites = sites
      log('info', 'cert', `admin 修改客户端证书“${c.name}”可访问的站点`)
      return c
    }),
  revokeClient: (id) =>
    delay(() => {
      const c = db.clients.find((x) => x.id === id) ?? fail('客户端证书不存在')
      c.state = 'revoked'
      c.revoked_at = iso(now())
      log('info', 'cert', `admin 吊销客户端证书“${c.name}”`)
      return c
    }),
  deleteClient: (id) =>
    delay(() => {
      const c = db.clients.find((x) => x.id === id) ?? fail('客户端证书不存在')
      if (c.state === 'ok') fail('有效的客户端证书要先吊销才能删除')
      db.clients = db.clients.filter((x) => x !== c)
      log('info', 'cert', `admin 删除客户端证书“${c.name}”`)
    }),

  listProviders: () => delay(() => providers),
  listCredentials: () => delay(() => (recompute(), db.creds.map(credView))),
  saveCredential: (input: CredentialInput) =>
    delay(() => {
      const p = providers.find((x) => x.id === input.provider) ?? fail('服务商不存在')
      let c = db.creds.find((x) => x.id === input.id)
      for (const f of p.fields) if (f.required && !input.values[f.key]) fail(`缺少 ${f.label}`)
      if (!c) {
        c = { id: newId('cr'), name: input.name, provider: input.provider, values: {}, used_by: [] }
        db.creds.push(c)
      }
      c.name = input.name
      c.provider = input.provider
      c.values = Object.fromEntries(p.fields.map((f) => [f.key, input.values[f.key] ?? '']))
      if (Object.values(input.values).some((v) => /bad|fail/i.test(v))) badCreds.add(c.id)
      else badCreds.delete(c.id)
      log('info', 'config', `admin 保存 DNS 凭据“${c.name}”`)
      recompute()
      return credView(c)
    }, 300),
  testCredential: async (input: CredentialInput) => {
    await sleep(1200)
    const saved = input.id ? db.creds.find((x) => x.id === input.id) : undefined
    const bad = Object.values(input.values).some((v) => /bad|fail/i.test(v)) || (!!saved && badCreds.has(saved.id))
    const r = bad ? { ok: false, message: '权限不足：不能列出域名' } : { ok: true, message: '' }
    if (saved) saved.last_test = { ...r, at: iso(now()) }
    return r
  },
  deleteCredential: (id) =>
    delay(() => {
      recompute()
      const c = db.creds.find((x) => x.id === id) ?? fail('凭据不存在')
      if (c.used_by.length) fail('凭据正在被证书使用')
      db.creds = db.creds.filter((x) => x !== c)
      log('info', 'config', `admin 删除 DNS 凭据“${c.name}”`)
    }),

  getSettings: () => delay(() => db.settings),
  saveSettings: (s) =>
    delay(() => {
      db.settings = clone(s)
      log('info', 'config', 'admin 修改了设置')
      return db.settings
    }),

  logs: () => delay(() => db.logs.slice(0, 100)),
  clearLogs: () =>
    delay(() => {
      db.logs = []
    }),
}
