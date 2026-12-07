// 由浏览器直接查 GitHub Release，后端不对外联网。
// fnOS 没有开放安装接口，只给出 .fpk 的下载链接，由用户在应用中心手动安装。

import { reactive } from 'vue'

export const REPO_URL = 'https://github.com/mrxxaxx/sitestation'
const API = 'https://api.github.com/repos/mrxxaxx/sitestation/releases?per_page=30'

export interface Release {
  version: string // 不带 v，例如 0.1.0
  date: string // 发布时间（ISO）
  notes: string // 更新日志（Markdown 列表，由 scripts/release-notes.sh 生成）
  download: string // 本机架构的 .fpk；没有时为空
  page: string // Release 页面
}

/** 解析 x.y.z 或 x.y.z-r（fnOS 的版本格式），不是这种格式返回 undefined。 */
export function parseVersion(v: string): number[] | undefined {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(?:-(\d+))?$/.exec(v.trim())
  return m ? [+m[1], +m[2], +m[3], m[4] ? +m[4] : 0] : undefined
}

export function newer(a: number[], b: number[]): boolean {
  for (let i = 0; i < 4; i++) if (a[i] !== b[i]) return a[i] > b[i]
  return false
}

interface GhRelease {
  tag_name: string
  draft: boolean
  published_at: string
  body: string | null
  html_url: string
  assets: { name: string; browser_download_url: string }[]
}

// 安装包名里的平台：GOARCH arm64 对应 arm，其余按 x86
let platform = 'x86'
export function setArch(arch?: string) {
  platform = arch === 'arm64' ? 'arm' : 'x86'
}

/** 全部发布版本，新的在前（包括预发布：v0.* 都标为预发布；跳过草稿和版本号不规范的）。 */
export async function fetchReleases(): Promise<Release[]> {
  const res = await fetch(API, { headers: { Accept: 'application/vnd.github+json' }, credentials: 'omit', referrerPolicy: 'no-referrer' })
  if (!res.ok) throw new Error(`GitHub ${res.status}`)
  const list = (await res.json()) as GhRelease[]
  return list
    .filter((r) => !r.draft && parseVersion(r.tag_name))
    .map((r) => ({
      version: r.tag_name.replace(/^v/, ''),
      date: r.published_at,
      notes: (r.body ?? '').slice(0, 8000),
      download: r.assets.find((a) => a.name.endsWith(`_${platform}.fpk`))?.browser_download_url ?? '',
      page: r.html_url,
    }))
    .sort((a, b) => (newer(parseVersion(a.version)!, parseVersion(b.version)!) ? -1 : 1))
}

/** new：有新版本，pending 是比当前新的各个版本（新的在前），pending[0] 是最新版。 */
export type CheckState = { s: 'idle' | 'checking' | 'latest' | 'failed'; err?: string } | { s: 'new'; pending: Release[] }

// store：商店版，由商店负责更新，不查 GitHub，也不显示检查更新
export const update = reactive<{ check: CheckState; dialog: boolean; store: boolean }>({ check: { s: 'idle' }, dialog: false, store: false })

const DAY = 24 * 3600 * 1000
const cacheKey = () => `sitestation.releases.${platform}`

function judge(list: Release[], current: string): CheckState {
  const cur = parseVersion(current)
  if (!cur) return { s: 'latest' } // 本地开发等版本号不规范时不提示
  const pending = list.filter((r) => newer(parseVersion(r.version)!, cur))
  return pending.length ? { s: 'new', pending } : { s: 'latest' }
}

/**
  * force=false（打开界面时）一天最多查一次，查不到就不提示；force=true（“关于”页）一定重新查，失败显示原因。
 */
export async function checkUpdate(current: string, force: boolean): Promise<void> {
  if (update.store || update.check.s === 'checking') return
  if (!force) {
    try {
      const c = JSON.parse(localStorage.getItem(cacheKey()) ?? 'null') as { at: number; list: Release[] } | null
      if (c && Array.isArray(c.list) && Date.now() - c.at < DAY) {
        update.check = judge(c.list, current)
        return
      }
    } catch {
      /* 缓存坏了就重新查 */
    }
  }
  const prev = update.check
  update.check = { s: 'checking' }
  try {
    const list = await fetchReleases()
    localStorage.setItem(cacheKey(), JSON.stringify({ at: Date.now(), list }))
    update.check = judge(list, current)
  } catch (e) {
    update.check = force ? { s: 'failed', err: e instanceof Error ? e.message : String(e) } : prev
  }
}

/** 把更新日志（Markdown 列表）拆成行：标题、列表项、普通文字。不渲染 HTML。 */
export function noteLines(md: string): { kind: 'h' | 'li' | 'p'; text: string }[] {
  return md
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean)
    .map((l) => {
      const h = /^#{1,6}\s+(.*)$/.exec(l)
      if (h) return { kind: 'h' as const, text: h[1] }
      const li = /^[-*]\s+(.*)$/.exec(l)
      if (li) return { kind: 'li' as const, text: li[1] }
      return { kind: 'p' as const, text: l }
    })
}
