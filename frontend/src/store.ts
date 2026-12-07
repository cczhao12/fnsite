import { ElMessage } from 'element-plus'
import { computed, reactive, ref, watch } from 'vue'
import { api, type Certificate, type ClientCert, type Credential, type LogEntry, type Provider, type ServiceStatus, type Settings, type Site } from './api'

// more 只在手机布局里有（标签叫“设置”）：设置项、关于平铺在一页上，日志从这里进
export type Page = 'home' | 'sites' | 'certs' | 'settings' | 'logs' | 'about' | 'more'
const pages: Page[] = ['home', 'sites', 'certs', 'settings', 'logs', 'about', 'more']

export const data = reactive({
  loaded: false,
  error: '',
  status: null as ServiceStatus | null,
  sites: [] as Site[],
  certs: [] as Certificate[],
  clients: [] as ClientCert[],
  creds: [] as Credential[],
  providers: [] as Provider[],
  settings: null as Settings | null,
  logs: [] as LogEntry[],
})

export async function loadAll() {
  try {
    const [status, sites, certs, clients, creds, providers, settings, logs] = await Promise.all([
      api.status(),
      api.listSites(),
      api.listCerts(),
      api.listClients(),
      api.listCredentials(),
      api.listProviders(),
      api.getSettings(),
      api.logs(),
    ])
    Object.assign(data, { status, sites, certs, clients, creds, providers, settings, logs, loaded: true, error: '' })
  } catch (e) {
    data.error = errText(e)
  }
}

/** 修改后刷新：站点状态依赖证书，证书的“站点数”依赖站点，所以一起刷新。 */
export async function refresh() {
  const [status, sites, certs, clients, creds, logs] = await Promise.all([
    api.status(),
    api.listSites(),
    api.listCerts(),
    api.listClients(),
    api.listCredentials(),
    api.logs(),
  ])
  Object.assign(data, { status, sites, certs, clients, creds, logs })
}

/** 需要提醒的客户端证书：有站点开着 mTLS 时，30 天内到期或已过期（没吊销）的。 */
export const clientAlerts = computed(() => {
  if (!data.sites.some((s) => s.enabled && s.proto === 'https' && s.mtls)) return []
  const now = Date.now()
  return data.clients.filter((c) => c.state === 'expired' || (c.state === 'ok' && !c.forever && Date.parse(c.not_after) - now <= 30 * 86400000))
})

let timer: ReturnType<typeof setInterval> | undefined
watch(
  () => data.certs.some((c) => c.state === 'pending'),
  (pending) => {
    if (pending && !timer) timer = setInterval(() => refresh().catch(() => {}), 2000)
    if (!pending && timer) {
      clearInterval(timer)
      timer = undefined
    }
  },
)

export function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}

/** 执行一个操作，失败时弹出错误；成功返回 true。 */
export async function run(fn: () => Promise<unknown>, okMsg?: string): Promise<boolean> {
  try {
    await fn()
    if (okMsg) ElMessage.success(okMsg)
    return true
  } catch (e) {
    ElMessage.error(errText(e))
    return false
  }
}

function pageFromHash(): Page {
  const p = location.hash.replace(/^#\/?/, '') as Page
  return pages.includes(p) ? p : 'home'
}
export const page = ref<Page>(pageFromHash())
// 保留 history.state：里面记着打开的弹出面板（lib/mobile.ts）
watch(page, (p) => history.replaceState(history.state, '', `#/${p}`))
let deep = false
window.addEventListener('hashchange', () => {
  deep = false
  page.value = pageFromHash()
})

/** 进入下一级页面（手机上从设置页进日志）：压一条历史记录，返回键回到上一页。 */
export function goDeeper(p: Page) {
  history.pushState(null, '', `#/${p}`)
  deep = true
  page.value = p
}

/** 切换底部标签：在下一级页面里时先退掉那条历史记录，再切过去。 */
export function goTab(p: Page) {
  if (!deep) {
    page.value = p
    return
  }
  window.addEventListener('hashchange', () => (page.value = p), { once: true })
  history.back()
}

/** 证书页的标签（概览里的按钮会直接跳到某个标签）。 */
export const certTab = ref<'certs' | 'clients' | 'creds'>('certs')

export function go(p: Page) {
  page.value = p
}

export const dialogs = reactive({
  site: { open: false, id: '' as string },
  cert: { open: false, source: '' as '' | 'acme' | 'upload' | 'self', names: [] as string[] },
})

export function openSite(id = '') {
  dialogs.site.id = id
  dialogs.site.open = true
}

/** 打开新增证书；带名字时预填，并直接跳到对应方式。 */
export function openCert(names: string[] = [], source: '' | 'acme' | 'upload' | 'self' = '') {
  dialogs.cert.names = names
  dialogs.cert.source = source
  dialogs.cert.open = true
}

export const certById = computed(() => new Map(data.certs.map((c) => [c.id, c])))
export const credById = computed(() => new Map(data.creds.map((c) => [c.id, c])))
export const providerById = computed(() => new Map(data.providers.map((p) => [p.id, p])))
