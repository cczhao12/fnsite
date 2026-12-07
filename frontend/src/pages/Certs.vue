<script setup lang="ts">
import { ElMessage, ElMessageBox } from 'element-plus'
import { computed, ref } from 'vue'
import { api, type Certificate, type ClientCert, type Credential } from '../api'
import ActionSheet, { type Act } from '../components/ActionSheet.vue'
import CredForm from '../components/CredForm.vue'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import FormRow from '../components/FormRow.vue'
import Modal from '../components/Modal.vue'
import Status from '../components/Status.vue'
import Tip from '../components/Tip.vue'
import Toggle from '../components/Toggle.vue'
import ClientScope from '../components/ClientScope.vue'
import PickSelect from '../components/PickSelect.vue'
import { copyText } from '../lib/clipboard'
import { openInFileManager } from '../lib/host'
import { mobile } from '../lib/mobile'
import { T } from '../i18n'
import { certCovers, daysLeft, usable } from '../lib/cert'
import { caName, certSourceSub, certStatus, expireText, fmtDate, fmtTime, maskKey, siteAddr } from '../lib/view'
import { certChoices } from '../lib/certopts'
import { hostError } from '../lib/validate'
import { certById, certTab, credById, data, errText, openCert, openSite, providerById, refresh, run } from '../store'

const C = T.certs
const providerName = (id: string) => providerById.value.get(id)?.name ?? id

const filter = ref<'all' | 'acme' | 'upload' | 'self'>('all')
const selCert = ref('')
const q = ref({ certs: '', clients: '', creds: '' })

// —— 客户端证书（mTLS）——
const CL = T.clients
const selClient = ref('')
const curClient = computed(() => data.clients.find((c) => c.id === selClient.value))
const clientRows = computed(() => data.clients.filter((c) => has(q.value.clients.trim().toLowerCase(), [c.name])))
function clientStatus(c: ClientCert): { dot: 'ok' | 'warn' | 'error' | 'off'; text: string } {
  if (c.state === 'revoked') return { dot: 'off', text: CL.revoked }
  if (c.state === 'expired') return { dot: 'error', text: CL.expired }
  const d = c.forever ? undefined : daysLeft(c.not_after)
  if (d !== undefined && d <= 30) return { dot: 'warn', text: CL.expiring(d) }
  return { dot: 'ok', text: CL.ok }
}
const issueOpen = ref(false)
const issueName = ref('')
const issueYears = ref(1)
const issueScope = ref<string[]>([])
// 列表里的“可访问”：全部，或站点名（站点删了或关了 mTLS 的不算）
function scopeText(c: ClientCert): string {
  if (!c.sites.length) return CL.scopeAllShort
  const names = c.sites
    .map((id) => data.sites.find((x) => x.id === id && x.proto === 'https' && x.mtls))
    .filter((x) => !!x)
    .map((x) => x.name || x.host)
  if (!names.length) return CL.scopeEmpty
  return names.length > 2 ? CL.scopeMore(names[0], names.length) : names.join('、')
}
const scopeOpen = ref(false)
const scopeEdit = ref<string[]>([])
function openScope() {
  const c = curClient.value
  if (!c) return
  scopeEdit.value = [...c.sites]
  scopeOpen.value = true
}
async function saveScope() {
  const c = curClient.value
  if (!c) return
  if (await run(() => api.setClientSites(c.id, scopeEdit.value), T.common.saved)) {
    scopeOpen.value = false
    await refresh()
  }
}
const issuing = ref(false)
// 签发结果（含私钥的 .p12）只留在这个弹窗里，关掉就丢掉
const issued = ref<{ file: string; password: string; blob: Blob } | null>(null)
const savedOk = ref(false) // 勾选“我已妥善保存”后才能关闭，免得误关后拿不回来
function openIssue() {
  issueName.value = ''
  issueYears.value = 1
  issueScope.value = []
  issued.value = null
  savedOk.value = false
  issueOpen.value = true
}
function closeIssue() {
  if (issued.value && !savedOk.value) return
  issueOpen.value = false
  issued.value = null
}
async function doIssue() {
  issuing.value = true
  try {
    const r = await api.issueClient(issueName.value.trim(), issueYears.value, issueScope.value)
    const bin = Uint8Array.from(atob(r.p12), (ch) => ch.charCodeAt(0))
    issued.value = { file: `${r.client.name.replace(/[\/:*?"<>|]/g, '_')}.p12`, password: r.password, blob: new Blob([bin], { type: 'application/x-pkcs12' }) }
    selClient.value = ''
    await refresh()
  } catch (e) {
    ElMessageBox.alert(errText(e))
  }
  issuing.value = false
}
function saveBlob(blob: Blob, name: string) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}
function downloadP12() {
  if (issued.value) saveBlob(issued.value.blob, issued.value.file)
}
// 密码单独存一个文件，不和 .p12 放在一起
function downloadPw() {
  if (!issued.value) return
  const name = issued.value.file.replace(/\.p12$/, '')
  saveBlob(new Blob([issued.value.password + '\n'], { type: 'text/plain' }), CL.pwFile(name))
}
async function copyPw() {
  if (issued.value && (await copyText(issued.value.password))) ElMessage.success(CL.copied)
}
const revokeOpen = ref(false)
async function doRevoke() {
  const c = curClient.value
  if (!c) return
  if (await run(() => api.revokeClient(c.id), CL.revokedOk)) {
    revokeOpen.value = false
    await refresh()
  }
}
async function removeClient() {
  const c = curClient.value
  if (!c) return
  try {
    await ElMessageBox.confirm(CL.removeConfirm(c.name), CL.remove, {
      confirmButtonText: T.common.delete,
      cancelButtonText: T.common.cancel,
      confirmButtonClass: 'el-button--danger',
      type: 'warning',
    })
  } catch {
    return
  }
  if (await run(() => api.deleteClient(c.id), T.common.deleted)) {
    selClient.value = ''
    await refresh()
  }
}
const has = (k: string, vals: (string | undefined)[]) => !k || vals.some((v) => v?.toLowerCase().includes(k))
const certRows = computed(() => {
  const k = q.value.certs.trim().toLowerCase()
  return data.certs
    .filter((c) => filter.value === 'all' || c.source === filter.value)
    .filter((c) => has(k, [...c.names, ...c.sites.map(siteLabel), caName(c), certSourceSub(c, credById.value, providerName)]))
})
const cur = computed(() => data.certs.find((c) => c.id === selCert.value))

function pickCert(c: Certificate) {
  selCert.value = selCert.value === c.id ? '' : c.id
}

async function renew() {
  const c = cur.value
  if (!c) return
  if (await run(() => api.renewCert(c.id), C.retryStarted)) await refresh()
}

const exportOpen = ref(false)
const exporting = ref(false)
function openExport() {
  exportOpen.value = true
}
async function doExport() {
  const c = cur.value
  if (!c) return
  exporting.value = true
  try {
    const blob = await api.exportCert(c.id)
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `${c.names[0].replace('*', 'wildcard')}.zip`
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
    exportOpen.value = false
    await refresh()
  } catch (e) {
    ElMessageBox.alert(errText(e))
  }
  exporting.value = false
}

function siteLabel(id: string) {
  const s = data.sites.find((x) => x.id === id)
  return s ? siteAddr(s) : id
}

// 使用的站点：先显示前几个，其余点开；展开后限高滚动，站点再多详情也不会无限变长
const SITES_SHOWN = 5
const sitesOpen = ref('')
function sitesOf(c: Certificate) {
  const all = c.sites.map((id) => ({ id, label: siteLabel(id) })).sort((a, b) => a.label.localeCompare(b.label))
  return sitesOpen.value === c.id ? all : all.slice(0, SITES_SHOWN)
}

const sharePath = (c: Certificate, d: string) => `${c.share_root}/${d}`
// 文件夹名同 Caddy 的存储：泛域名的 *. 换成了 wildcard_.
const domainOf = (d: string) => d.replace(/^wildcard_\./, '*.')
function openShare(c: Certificate, d: string) {
  run(() => openInFileManager(sharePath(c, d)))
}
async function copyShare(c: Certificate, d: string) {
  if (await copyText(sharePath(c, d))) ElMessage.success(C.shareCopied)
}

async function setShare(c: Certificate, share: boolean) {
  if (await run(() => api.setCertShare(c.id, share))) await refresh()
}

function onOp(cmd: 'retry' | 'export' | 'delete') {
  if (cmd === 'retry') renew()
  else if (cmd === 'export') openExport()
  else delOpen.value = true
}

const assignOpen = ref(false)
const assigning = ref(false)
const assignSel = ref<Record<string, string>>({})
const httpsSites = computed(() => data.sites.filter((s) => s.proto === 'https'))
function openAssign() {
  assignSel.value = Object.fromEntries(httpsSites.value.map((s) => [s.id, s.cert_id || 'auto']))
  assignOpen.value = true
}
async function saveAssign() {
  const changed = httpsSites.value.filter((s) => (assignSel.value[s.id] === 'auto' ? '' : assignSel.value[s.id]) !== s.cert_id)
  if (!changed.length) {
    assignOpen.value = false
    return
  }
  assigning.value = true
  const ok = await run(async () => {
    for (const s of changed) {
      const { issues: _issues, ...input } = s
      await api.saveSite({ ...input, cert_id: assignSel.value[s.id] === 'auto' ? '' : assignSel.value[s.id] })
    }
  }, C.assignDone(changed.length))
  assigning.value = false
  await refresh()
  if (ok) assignOpen.value = false
}

const delOpen = ref(false)
const impact = computed(() => {
  const c = cur.value
  if (!c) return { revert: [] as string[], lose: [] as string[] }
  const revert = data.sites.filter((s) => s.cert_id === c.id).map((s) => s.host)
  const lose = data.sites
    .filter((s) => s.proto === 'https' && certCovers(c, s.host))
    .filter((s) => !data.certs.some((o) => o.id !== c.id && usable(o) && certCovers(o, s.host)))
    .map((s) => s.host)
  return { revert, lose }
})
async function doDelete() {
  const c = cur.value
  if (!c) return
  if (await run(() => api.deleteCert(c.id), T.common.deleted)) {
    delOpen.value = false
    selCert.value = ''
    await refresh()
  }
}

const selCred = ref('')
const curCred = computed(() => data.creds.find((c) => c.id === selCred.value))
const credRows = computed(() => {
  const k = q.value.creds.trim().toLowerCase()
  return data.creds.filter((c) => has(k, [c.name, providerName(c.provider), credKey(c)]))
})
const credOpen = ref(false)
const editing = ref<Credential | undefined>()
const credForm = ref<InstanceType<typeof CredForm>>()
const savingCred = ref(false)
const testingId = ref('')

function pickCred(c: Credential) {
  selCred.value = selCred.value === c.id ? '' : c.id
}
function openCred(c?: Credential) {
  editing.value = c
  credOpen.value = true
}
async function saveCred() {
  const input = credForm.value?.validate()
  if (!input) return
  savingCred.value = true
  if (await run(() => api.saveCredential(input), T.credDlg.saved(input.name))) {
    credOpen.value = false
    await refresh()
  }
  savingCred.value = false
}
async function testCred(c: Credential) {
  testingId.value = c.id
  await run(() => api.testCredential({ id: c.id, name: c.name, provider: c.provider, values: c.values }))
  testingId.value = ''
  await refresh()
}
async function deleteCred(c: Credential) {
  if (c.used_by.length) {
    ElMessageBox.alert(T.creds.inUse(c.used_by.map((id) => certById.value.get(id)?.names[0] ?? id).join('、')), T.creds.remove, { confirmButtonText: T.common.ok })
    return
  }
  try {
    await ElMessageBox.confirm(T.creds.removeConfirm(c.name), T.creds.remove, {
      confirmButtonText: T.common.delete,
      cancelButtonText: T.common.cancel,
      confirmButtonClass: 'el-button--danger',
      type: 'warning',
    })
  } catch {
    return
  }
  if (await run(() => api.deleteCredential(c.id), T.common.deleted)) {
    selCred.value = ''
    await refresh()
  }
}
function credKey(c: Credential): string {
  const p = providerById.value.get(c.provider)
  // 优先显示非机密字段；只有机密字段时（Cloudflare 的 Token）显示它打码后的样子
  const fld = p?.fields.find((f) => !f.secret) ?? p?.fields[0]
  return fld && c.values[fld.key] ? maskKey(c.values[fld.key]) : T.creds.keySaved
}

// —— 手机布局：每张卡片右边的 ⋯ 打开操作面板，操作和桌面工具栏一致 ——
// 证书卡片的重点是还能用多久：剩余天数 + 有效期进度（生效到到期）
function life(c: Certificate) {
  if (!c.not_after || c.state === 'pending' || c.state === 'failed') return undefined
  const d = daysLeft(c.not_after)!
  const end = Date.parse(c.not_after)
  const start = c.not_before ? Date.parse(c.not_before) : end - 90 * 86400000
  const pct = d < 0 ? 0 : Math.min(100, Math.max(3, ((end - Date.now()) / (end - start)) * 100))
  // 不到 1 天显示小时：自签证书有效期只有 12 小时、自动续签，“0 天后到期”像是马上要过期
  if (d === 0) {
    const h = Math.max(1, Math.floor((end - Date.now()) / 3600000))
    return { num: h, unit: C.mLeftHours, renew: c.source === 'upload' ? C.mManual : C.mAuto, pct, tone: certStatus(c).dot }
  }
  return { num: Math.abs(d), unit: d < 0 ? C.mAgo : C.mLeft, renew: c.source === 'upload' ? C.mManual : C.mAuto, pct, tone: certStatus(c).dot }
}
// 客户端证书卡片的重点是能访问哪些站点
function scopeTags(c: ClientCert): string[] {
  if (!c.sites.length) return [CL.mAll]
  const names = c.sites
    .map((id) => data.sites.find((x) => x.id === id && x.proto === 'https' && x.mtls))
    .filter((x) => !!x)
    .map((x) => x.name || x.host)
  return names.length ? names : [CL.scopeEmpty]
}
const sheet = ref<{ open: boolean; icon: 'cert' | 'key'; title: string; sub: string; tiles: Act[]; rows: Act[] }>({ open: false, icon: 'cert', title: '', sub: '', tiles: [], rows: [] })
function certActs(c: Certificate) {
  selCert.value = c.id
  sheet.value = {
    open: true,
    icon: 'cert',
    title: c.names[0],
    sub: [certStatus(c).text, caName(c)].filter(Boolean).join(' · '),
    tiles: [],
    rows: [
      { label: C.retry, icon: 'refresh', act: renew, disabled: c.state !== 'failed' },
      { label: C.export, icon: 'download', act: openExport, disabled: !c.not_after },
      { label: C.remove, icon: 'trash', danger: true, act: () => (delOpen.value = true) },
    ],
  }
}
function clientActs(c: ClientCert) {
  selClient.value = c.id
  sheet.value = {
    open: true,
    icon: 'key',
    title: c.name,
    sub: [clientStatus(c).text, scopeText(c)].join(' · '),
    tiles: [],
    rows: [
      { label: CL.editScope, icon: 'edit', act: openScope, disabled: c.state !== 'ok' },
      { label: CL.revoke, icon: 'ban', act: () => (revokeOpen.value = true), disabled: c.state !== 'ok' },
      { label: CL.remove, icon: 'trash', danger: true, act: removeClient, disabled: c.state === 'ok' },
    ],
  }
}
function credActs(c: Credential) {
  selCred.value = c.id
  sheet.value = {
    open: true,
    icon: 'key',
    title: c.name,
    sub: `${providerName(c.provider)} · ${credKey(c)}`,
    tiles: [
      { label: T.common.edit, icon: 'edit', act: () => openCred(c) },
      { label: T.creds.test, icon: 'refresh', act: () => testCred(c), disabled: !!testingId.value },
    ],
    rows: [{ label: T.creds.remove, icon: 'trash', danger: true, act: () => deleteCred(c) }],
  }
}
function fabAdd() {
  if (certTab.value === 'certs') openCert()
  else if (certTab.value === 'clients') openIssue()
  else openCred()
}
</script>

<template>
  <section class="page" :class="{ fabp: mobile }">
    <template v-if="mobile">
      <div class="mtabs">
        <span :class="{ on: certTab === 'certs' }" @click="certTab = 'certs'">{{ C.tabCerts }}<em>{{ data.certs.length }}</em></span>
        <span :class="{ on: certTab === 'clients' }" @click="certTab = 'clients'">{{ CL.tab }}<em>{{ data.clients.length }}</em></span>
        <span :class="{ on: certTab === 'creds' }" @click="certTab = 'creds'">{{ C.tabCreds }}<em>{{ data.creds.length }}</em></span>
      </div>
      <input v-if="certTab === 'certs' ? data.certs.length : certTab === 'clients' ? data.clients.length : data.creds.length" v-model="q[certTab]" type="search" class="search msearch" :placeholder="certTab === 'certs' ? C.search : certTab === 'clients' ? CL.search : T.creds.search" />
    </template>
    <div v-else class="ptabs">
      <span :class="{ on: certTab === 'certs' }" @click="certTab = 'certs'">{{ C.tabCerts }}<em>{{ data.certs.length }}</em></span>
      <span :class="{ on: certTab === 'clients' }" @click="certTab = 'clients'">{{ CL.tab }}<em>{{ data.clients.length }}</em></span>
      <span :class="{ on: certTab === 'creds' }" @click="certTab = 'creds'">{{ C.tabCreds }}<em>{{ data.creds.length }}</em></span>
      <input v-if="certTab === 'certs' ? data.certs.length : certTab === 'clients' ? data.clients.length : data.creds.length" v-model="q[certTab]" class="search tsearch" :placeholder="certTab === 'certs' ? C.search : certTab === 'clients' ? CL.search : T.creds.search" />
    </div>

    <template v-if="certTab === 'certs'">
      <template v-if="data.certs.length">
        <div v-if="mobile" class="mtools">
          <div class="pills">
            <span :class="{ on: filter === 'all' }" @click="filter = 'all'">{{ C.filterAll }}</span>
            <span :class="{ on: filter === 'acme' }" @click="filter = 'acme'">{{ C.filterAcme }}</span>
            <span :class="{ on: filter === 'upload' }" @click="filter = 'upload'">{{ C.filterUpload }}</span>
            <span :class="{ on: filter === 'self' }" @click="filter = 'self'">{{ C.filterSelf }}</span>
          </div>
          <button class="btn sm soft" @click="openAssign">{{ C.assign }}</button>
        </div>
        <div v-else class="bar">
          <button class="btn" @click="openCert()"><Icon name="plus" />{{ C.add }}</button>
          <el-dropdown trigger="click" :disabled="!cur" @command="onOp">
            <button class="btn" :disabled="!cur">{{ C.ops }} ▾</button>
            <template #dropdown>
              <el-dropdown-menu>
                <!-- 未到期的证书由 Caddy 在到期前自动续期，这里只提供失败后的立即重试 -->
                <el-dropdown-item command="retry" :disabled="cur?.state !== 'failed'">{{ C.retry }}</el-dropdown-item>
                <el-dropdown-item command="export" :disabled="!cur?.not_after">{{ C.export }}</el-dropdown-item>
                <el-dropdown-item command="delete" divided>{{ C.remove }}</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <button class="btn" @click="openAssign">{{ C.assign }}</button>
          <span class="vsep" />
          <div class="pills">
            <span :class="{ on: filter === 'all' }" @click="filter = 'all'">{{ C.filterAll }}</span>
            <span :class="{ on: filter === 'acme' }" @click="filter = 'acme'">{{ C.filterAcme }}</span>
            <span :class="{ on: filter === 'upload' }" @click="filter = 'upload'">{{ C.filterUpload }}</span>
            <span :class="{ on: filter === 'self' }" @click="filter = 'self'">{{ C.filterSelf }}</span>
          </div>
          <div v-if="data.certs.some((x) => x.source === 'self')" class="r">
            <a class="btn" :href="api.rootCAUrl()" download="sitestation-root-ca.crt">{{ C.downloadRoot }}</a>
            <Tip :text="C.rootTip" />
          </div>
        </div>
        <div class="scroll">
          <div class="clist">
            <div v-for="c in certRows" :key="c.id" class="ci" :class="{ sel: selCert === c.id }">
              <div v-if="mobile" class="mcert" @click="pickCert(c)">
                <div class="mc-h">
                  <span class="mic"><Icon name="cert" /></span>
                  <div class="mmid">
                    <div class="mh">{{ c.names[0] }}</div>
                    <div v-if="c.names.length > 1" class="ms al">{{ c.names.slice(1).join('、') }}</div>
                  </div>
                  <button class="mdots" type="button" :aria-label="T.common.more" @click.stop="certActs(c)"><Icon name="more" /></button>
                </div>
                <div v-if="life(c)" class="life">
                  <div class="lt"><b :class="life(c)!.tone">{{ life(c)!.num }}</b><span>{{ life(c)!.unit }}，{{ life(c)!.renew }}</span><em>{{ fmtDate(c.not_after!) }}</em></div>
                  <div class="lbar"><i :class="life(c)!.tone" :style="{ width: life(c)!.pct + '%' }" /></div>
                </div>
                <div v-else class="mstate" :class="certStatus(c).dot">
                  <Status :dot="certStatus(c).dot" :text="certStatus(c).text" />
                  <small v-if="certStatus(c, true).sub">{{ certStatus(c, true).sub }}</small>
                </div>
                <div class="mc-f">
                  <span>{{ [caName(c), certSourceSub(c, credById, providerName)].filter(Boolean).join(' · ') }}</span>
                  <span class="nw">{{ C.mSites(c.sites.length) }}</span>
                </div>
              </div>
              <div v-else class="chd" @click="pickCert(c)">
                <span class="lock" :class="certStatus(c).dot"><Icon name="cert" /></span>
                <div class="cmain">
                  <div class="cl1">
                    <span class="mono nm">{{ c.names[0] }}</span>
                    <span v-if="c.names.length > 1" class="more">+{{ c.names.length - 1 }}</span>
                    <span class="exp" :class="certStatus(c).dot">{{ expireText(c).main }}</span>
                  </div>
                  <div class="cl2">{{ [caName(c), certSourceSub(c, credById, providerName)].filter(Boolean).join(' · ') }}</div>
                </div>
                <Status :dot="certStatus(c).dot" :text="certStatus(c).text" />
                <Icon name="chevron" class="chev" :class="{ open: selCert === c.id }" />
              </div>
              <div v-if="selCert === c.id" class="cbody">
                <span class="k">{{ C.dNames }}</span>
                <span class="v mono">{{ c.names.join('、') }}</span>
                <span class="k">{{ C.dExpire }}</span>
                <span class="v">{{ expireText(c).main }}<template v-if="expireText(c).sub"> · {{ expireText(c).sub }}</template></span>
                <template v-if="c.source === 'self'">
                  <span class="k">{{ C.dRoot }}</span>
                  <span class="v root">
                    <a class="btn sm" :href="api.rootCAUrl()" download="sitestation-root-ca.crt">{{ C.downloadRoot }}</a>
                    <span class="muted">{{ C.rootDesc }}</span>
                  </span>
                </template>
                <span class="k">{{ C.dSites }}</span>
                <span class="v">
                  <span v-if="c.sites.length" class="sites" :class="{ open: sitesOpen === c.id }">
                    <a v-for="s in sitesOf(c)" :key="s.id" href="#" class="site" @click.prevent="openSite(s.id)">{{ s.label }}</a>
                    <a v-if="c.sites.length > SITES_SHOWN" href="#" class="more-sites" @click.prevent="sitesOpen = sitesOpen === c.id ? '' : c.id">
                      {{ sitesOpen === c.id ? C.sitesLess : C.sitesMore(c.sites.length) }}
                    </a>
                  </span>
                  <span v-else class="muted">{{ C.dNoSite }}</span>
                </span>
                <template v-if="c.state === 'pending' && certStatus(c).sub">
                  <span class="k">{{ C.dProgress }}</span>
                  <span class="v">{{ certStatus(c).sub }}</span>
                </template>
                <span class="k">{{ C.dShare }}</span>
                <div class="v share">
                  <div class="sh-head">
                    <label class="swl"><Toggle :model-value="!!c.share" :label="C.shareOn" @update:model-value="(v: boolean) => setShare(c, v)" /><span>{{ C.shareOn }}</span></label>
                    <Tip :text="C.shareDesc" />
                  </div>
                  <template v-if="c.share">
                    <div v-if="c.share_error" class="bad">{{ C.shareFailed }}{{ c.share_error }}</div>
                    <div v-if="c.share_dirs?.length" class="sh-list">
                      <div v-for="d in c.share_dirs" :key="d" class="sh-row">
                        <Icon name="folder" class="sh-ic" />
                        <span class="sh-dom mono">{{ domainOf(d) }}</span>
                        <span class="sh-path mono">certs/{{ d }}</span>
                        <button class="btn sm" @click="openShare(c, d)">{{ C.shareOpen }}</button>
                        <button class="btn sm" @click="copyShare(c, d)">{{ C.shareCopy }}</button>
                      </div>
                    </div>
                    <div v-else-if="!c.share_error" class="muted">{{ C.sharePending }}</div>
                  </template>
                </div>
                <template v-if="c.state === 'failed' && c.error">
                  <span class="k">{{ C.dError }}</span>
                  <span class="v bad">{{ c.error }}</span>
                </template>
              </div>
            </div>
          </div>
        </div>
      </template>
      <Empty v-else icon="cert" :title="C.empty" :desc="C.emptyDesc">
        <button class="btn pri" @click="openCert()"><Icon name="plus" />{{ T.home.addCert }}</button>
      </Empty>
    </template>

    <template v-else-if="certTab === 'clients'">
      <template v-if="data.clients.length && mobile">
        <div v-for="c in clientRows" :key="c.id" class="mc mclient" :class="{ off: c.state === 'revoked' }" @click="clientActs(c)">
          <div class="mc-h">
            <span class="mic"><Icon name="license" /></span>
            <div class="mmid">
              <div class="mh">{{ c.name }}</div>
              <div class="ms"><Status :dot="clientStatus(c).dot" :text="clientStatus(c).text" /></div>
            </div>
            <button class="mdots" type="button" :aria-label="T.common.more" @click.stop="clientActs(c)"><Icon name="more" /></button>
          </div>
          <div class="acc">
            <span class="ak">{{ CL.mAccess }}</span>
            <span v-for="t in scopeTags(c)" :key="t" class="stag">{{ t }}</span>
          </div>
          <div class="mc-f">
            <span>{{ CL.colIssued }} {{ fmtDate(c.issued_at) }}</span>
            <span>{{ CL.colExpire }} {{ c.forever ? CL.forever : fmtDate(c.not_after) }}</span>
          </div>
        </div>
        <div class="mnote">{{ CL.desc }}</div>
      </template>
      <template v-else-if="data.clients.length">
        <div class="bar">
          <button class="btn" @click="openIssue"><Icon name="plus" />{{ CL.issue }}</button>
          <button class="btn" :disabled="!curClient || curClient.state !== 'ok'" @click="openScope">{{ CL.editScope }}</button>
          <button class="btn" :disabled="!curClient || curClient.state !== 'ok'" @click="revokeOpen = true">{{ CL.revoke }}</button>
          <button class="btn" :disabled="!curClient || curClient.state === 'ok'" @click="removeClient">{{ CL.remove }}</button>
          <div class="r note">{{ CL.desc }}</div>
        </div>
        <div class="scroll">
          <table class="tbl click">
            <thead>
              <tr>
                <th>{{ CL.colName }}</th>
                <th>{{ CL.colState }}</th>
                <th>{{ CL.colScope }}</th>
                <th>{{ CL.colIssued }}</th>
                <th>{{ CL.colExpire }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in clientRows" :key="c.id" :class="{ sel: selClient === c.id }" @click="selClient = selClient === c.id ? '' : c.id">
                <td class="b0 nw">{{ c.name }}</td>
                <td><Status :dot="clientStatus(c).dot" :text="clientStatus(c).text" /></td>
                <td>{{ scopeText(c) }}</td>
                <td>{{ fmtDate(c.issued_at) }}</td>
                <td>{{ c.forever ? CL.forever : fmtDate(c.not_after) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <Empty v-else icon="cert" :title="CL.empty" :desc="CL.emptyDesc">
        <button class="btn pri" @click="openIssue"><Icon name="plus" />{{ CL.issue }}</button>
      </Empty>

      <Modal :open="issueOpen" :title="CL.dlgTitle" small @close="closeIssue">
        <div class="issue-body">
        <template v-if="!issued">
          <FormRow :label="CL.name" required>
            <input v-model="issueName" class="inp" :placeholder="CL.namePh" />
          </FormRow>
          <FormRow :label="CL.valid">
            <PickSelect v-if="mobile" v-model="issueYears" :options="[1, 2, 5, 10, 0].map((n) => ({ value: n, label: CL.years(n) }))" :title="CL.valid" />
            <el-select v-else v-model="issueYears" style="width: 100%">
              <el-option v-for="n in [1, 2, 5, 10, 0]" :key="n" :label="CL.years(n)" :value="n" />
            </el-select>
          </FormRow>
          <FormRow :label="CL.scope">
            <ClientScope v-model="issueScope" />
          </FormRow>
        </template>
        <template v-else>
          <div class="banner ok"><span class="bi">✓</span><span>{{ CL.doneTitle }}</span></div>
          <div class="p12">
            <span class="k">{{ CL.fileLabel }}</span>
            <span class="v"><span class="mono">{{ issued.file }}</span><button class="btn sm" @click="downloadP12">{{ CL.download }}</button></span>
            <span class="k">{{ CL.password }}</span>
            <span class="v"><span class="mono pw">{{ issued.password }}</span><button class="btn sm" @click="copyPw">{{ CL.copy }}</button><button class="btn sm" @click="downloadPw">{{ CL.download }}</button></span>
          </div>
          <div class="muted keynote">{{ CL.keyNote }}</div>
        </template>
        </div>
        <template #footer>
          <template v-if="!issued">
            <button class="btn cancel" @click="closeIssue">{{ T.common.cancel }}</button>
            <button class="btn pri" :disabled="!issueName.trim() || issuing" @click="doIssue">{{ CL.issue }}</button>
          </template>
          <template v-else>
            <el-checkbox v-model="savedOk" :label="CL.saved" class="saved" />
            <button class="btn pri" :disabled="!savedOk" @click="closeIssue">{{ T.common.done }}</button>
          </template>
        </template>
      </Modal>

      <Modal :open="scopeOpen" :title="CL.scopeTitle(curClient?.name ?? '')" small @close="scopeOpen = false">
        <FormRow :label="CL.scope">
          <ClientScope v-model="scopeEdit" />
        </FormRow>
        <template #footer>
          <button class="btn cancel" @click="scopeOpen = false">{{ T.common.cancel }}</button>
          <button class="btn pri" @click="saveScope">{{ T.common.save }}</button>
        </template>
      </Modal>

      <Modal :open="revokeOpen" :title="CL.revoke" small @close="revokeOpen = false">
        <div class="kv-text">{{ CL.revokeConfirm(curClient?.name ?? '') }}</div>
        <template #footer>
          <button class="btn cancel" @click="revokeOpen = false">{{ T.common.cancel }}</button>
          <button class="btn pri" @click="doRevoke">{{ CL.revoke }}</button>
        </template>
      </Modal>
    </template>

    <template v-else>
      <template v-if="data.creds.length && mobile">
        <!-- DNS 凭据信息少，不分重点区：一行卡片，左边名称、服务商、打码的密钥，右边测试结果和在用证书数 -->
        <div v-for="c in credRows" :key="c.id" class="mc mcred" @click="credActs(c)">
          <span class="mic"><Icon name="key" /></span>
          <div class="mmid">
            <div class="mh">{{ c.name }}<span class="pv">{{ providerName(c.provider) }}</span></div>
            <div class="ms mono">{{ credKey(c) }}</div>
          </div>
          <div class="cr">
            <span class="ms">
              <Status v-if="c.last_test" :dot="c.last_test.ok ? 'ok' : 'error'" :text="c.last_test.ok ? T.creds.testOk : T.creds.testFail" />
              <Status v-else dot="off" :text="T.creds.never" />
            </span>
            <small>{{ T.creds.usedBy(c.used_by.length) }}</small>
          </div>
        </div>
        <div class="mnote">{{ T.creds.hint }}</div>
      </template>
      <template v-else-if="data.creds.length">
        <div class="bar">
          <button class="btn" @click="openCred()"><Icon name="plus" />{{ T.creds.add }}</button>
          <button class="btn" :disabled="!curCred" @click="openCred(curCred)">{{ T.creds.edit }}</button>
          <button class="btn" :disabled="!curCred || !!testingId" @click="curCred && testCred(curCred)">{{ testingId ? T.creds.testing : T.creds.test }}</button>
          <button class="btn" :disabled="!curCred" @click="curCred && deleteCred(curCred)">{{ T.creds.remove }}</button>
          <div class="r note">{{ T.creds.desc }}</div>
        </div>
        <div class="scroll">
          <!-- 列宽固定：测试失败的报错可能很长，单行省略，悬停看全文 -->
          <table class="tbl click fixed">
            <colgroup>
              <col style="width: 14%" />
              <col style="width: 16%" />
              <col style="width: 16%" />
              <col />
              <col style="width: 16%" />
            </colgroup>
            <thead>
              <tr>
                <th>{{ T.creds.colName }}</th>
                <th>{{ T.creds.colProvider }}</th>
                <th>{{ T.creds.colKey }}</th>
                <th>{{ T.creds.colTest }}</th>
                <th>{{ T.creds.colUsed }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in credRows" :key="c.id" :class="{ sel: selCred === c.id }" @click="pickCred(c)" @dblclick="openCred(c)">
                <td class="b0 nw">{{ c.name }}</td>
                <td class="nw">{{ providerName(c.provider) }}</td>
                <td class="mono">{{ credKey(c) }}</td>
                <td :title="c.last_test && !c.last_test.ok ? c.last_test.message : undefined">
                  <Status v-if="c.last_test" :dot="c.last_test.ok ? 'ok' : 'error'" :text="c.last_test.ok ? T.creds.testOk : T.creds.testFail" :sub="fmtTime(c.last_test.at) + (c.last_test.ok ? '' : ' · ' + c.last_test.message)" />
                  <span v-else>{{ T.creds.never }}</span>
                </td>
                <td class="mono" :title="c.used_by.map((id) => certById.get(id)?.names[0] ?? id).join('、') || undefined">{{ c.used_by.map((id) => certById.get(id)?.names[0] ?? id).join('、') || T.common.none }}</td>
              </tr>
            </tbody>
          </table>
          <div class="hint">{{ T.creds.hint }}</div>
        </div>
      </template>
      <Empty v-else icon="cert" :title="T.creds.empty" :desc="T.creds.emptyDesc">
        <button class="btn pri" @click="openCred()"><Icon name="plus" />{{ T.creds.add }}</button>
      </Empty>
    </template>

    <Modal :open="exportOpen" :title="T.exportDlg.title" small @close="exportOpen = false">
      <div class="kv-text">
        {{ T.exportDlg.cert }}<span class="mono">{{ cur?.names.join(', ') }}</span><br />
        {{ T.exportDlg.files }}<span class="mono">{{ T.exportDlg.filesVal }}</span><br />
        <span class="muted">{{ T.exportDlg.logged }}</span>
      </div>
      <template #footer>
        <button class="btn cancel" @click="exportOpen = false">{{ T.common.cancel }}</button>
        <button class="btn pri" :disabled="exporting" @click="doExport">{{ T.exportDlg.export }}</button>
      </template>
    </Modal>

    <Modal :open="delOpen" :title="T.certDel.title" small @close="delOpen = false">
      <div class="kv-text">{{ T.certDel.confirm(cur?.names.join(', ') ?? '') }}</div>
      <div v-if="impact.revert.length" class="impact">
        <div>{{ T.certDel.revert }}</div>
        <div class="mono">{{ impact.revert.join('、') }}</div>
      </div>
      <div v-if="impact.lose.length" class="impact bad">
        <div>{{ T.certDel.lose }}</div>
        <div class="mono">{{ impact.lose.join('、') }}</div>
      </div>
      <div v-if="!impact.revert.length && !impact.lose.length" class="impact muted">{{ T.certDel.noImpact }}</div>
      <template #footer>
        <button class="btn cancel" @click="delOpen = false">{{ T.common.cancel }}</button>
        <button class="btn dng solid" @click="doDelete">{{ T.common.delete }}</button>
      </template>
    </Modal>

    <Modal fixed :open="assignOpen" :title="C.assignTitle" @close="assignOpen = false">
      <table v-if="httpsSites.length" class="tbl assign">
        <colgroup>
          <col style="width: 40%" />
          <col style="width: 60%" />
        </colgroup>
        <thead>
          <tr>
            <th>{{ C.assignSite }}</th>
            <th>{{ C.assignCert }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="s in httpsSites" :key="s.id">
            <td class="b0">
              {{ siteAddr(s) }}
              <span v-if="s.name" class="sub">{{ s.name }}</span>
            </td>
            <td>
              <PickSelect
                v-if="mobile"
                v-model="assignSel[s.id]"
                :options="certChoices(s.host, !hostError(s.host), data.certs, assignSel[s.id] === 'auto' ? '' : assignSel[s.id])"
                :title="siteAddr(s)"
              />
              <el-select v-else v-model="assignSel[s.id]" class="full" :class="{ nocover: !data.certs.some((c) => certCovers(c, s.host)) }">
                <el-option v-for="o in certChoices(s.host, !hostError(s.host), data.certs, assignSel[s.id] === 'auto' ? '' : assignSel[s.id])" :key="o.value" :label="o.label" :value="o.value" />
              </el-select>
            </td>
          </tr>
        </tbody>
      </table>
      <Empty v-else icon="site" :title="C.assignEmpty" />
      <template #footer>
        <button class="btn cancel" @click="assignOpen = false">{{ T.common.cancel }}</button>
        <button class="btn pri" :disabled="assigning" @click="saveAssign">{{ T.common.save }}</button>
      </template>
    </Modal>

    <Modal :fixed="420" :open="credOpen" :title="editing ? T.credDlg.titleEdit : T.credDlg.titleNew" @close="credOpen = false">
      <CredForm v-if="credOpen" ref="credForm" :cred="editing" />
      <template #footer>
        <button class="btn cancel" @click="credOpen = false">{{ T.common.cancel }}</button>
        <button class="btn pri" :disabled="savingCred" @click="saveCred">{{ T.common.save }}</button>
      </template>
    </Modal>

    <template v-if="mobile">
      <button class="mfab" type="button" :aria-label="T.common.add" @click="fabAdd"><Icon name="plus" /></button>
      <ActionSheet :open="sheet.open" :icon="sheet.icon" :title="sheet.title" :sub="sheet.sub" :tiles="sheet.tiles" :rows="sheet.rows" @close="sheet.open = false" />
    </template>
  </section>
</template>

<style scoped>
.clist {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.ci {
  border-radius: 8px;
  background: var(--card);
  border: 1px solid transparent;
}
.ci.sel {
  border-color: var(--primary);
  background: var(--sel);
}
.chd {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 12px 16px;
  cursor: pointer;
  user-select: none;
}
.lock {
  width: 32px;
  height: 32px;
  border-radius: 8px;
  flex: none;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--success-bg);
  color: var(--success);
}
.lock.warn {
  background: var(--warning-bg);
  color: var(--warning);
}
.lock.error {
  background: var(--danger-bg);
  color: var(--danger);
}
.lock.pending {
  background: var(--primary-bg);
  color: var(--primary);
}
.cmain {
  flex: 1;
  min-width: 0;
}
.cl1 {
  display: flex;
  align-items: baseline;
  gap: 8px;
  white-space: nowrap;
}
.nm {
  color: var(--text-0);
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
}
.more {
  font-size: 12px;
  color: var(--text-3);
}
.exp {
  font-size: 13px;
  color: var(--success);
}
.exp.warn {
  color: var(--warning);
}
.exp.error {
  color: var(--danger);
}
.exp.pending {
  color: var(--text-3);
}
.cl2 {
  margin-top: 3px;
  font-size: 12px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.chev {
  width: 14px;
  height: 14px;
  margin-left: 4px;
  color: var(--text-3);
  transition: transform 0.15s;
}
.chev.open {
  transform: rotate(180deg);
}
.cbody {
  display: grid;
  grid-template-columns: 96px 1fr;
  gap: 8px 12px;
  padding: 2px 16px 14px 62px;
  font-size: 13px;
}
.cbody .k {
  color: var(--text-3);
}
.cbody .v {
  color: var(--text-1);
  min-width: 0;
  word-break: break-all;
}
.cbody .site {
  display: inline-block;
  margin-right: 14px;
  white-space: nowrap;
  word-break: normal;
}
.cbody .sites {
  line-height: 1.9;
}
.cbody .sites.open {
  display: block;
  max-height: 120px;
  overflow-y: auto;
}
.cbody .more-sites {
  color: var(--text-2);
  white-space: nowrap;
}
.cbody .bad {
  color: var(--danger);
}
/* 标签栏右侧：和标签文字对齐，不撑高标签栏 */
.tsearch {
  margin-left: auto;
  align-self: center;
  margin-top: -12px;
}
/* 签发前后两步同高，弹窗不跳 */
.issue-body {
  min-height: 186px;
}
.saved {
  margin-right: 8px;
  height: auto;
}
.p12 {
  display: grid;
  grid-template-columns: 84px 1fr;
  gap: 10px 12px;
  align-items: center;
  margin-top: 16px;
  font-size: 13px;
}
.p12 .k {
  color: var(--text-3);
}
.p12 .v {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--text-0);
}
.p12 .pw {
  font-size: 14px;
}
.keynote {
  margin-top: 14px;
  font-size: 12px;
}
.cbody .root {
  display: flex;
  align-items: center;
  gap: 10px;
}
.cbody .share {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.cbody .sh-head {
  display: flex;
  align-items: center;
  gap: 6px;
}
.cbody .swl {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
}
/* 每个域名一行：图标、域名、文件夹，按钮靠右对齐 */
.cbody .sh-list {
  display: grid;
  grid-template-columns: 16px auto 1fr auto auto;
  align-items: center;
  column-gap: 10px;
  row-gap: 6px;
}
.cbody .sh-row {
  display: contents;
}
.cbody .sh-ic {
  width: 16px;
  height: 16px;
  color: var(--text-3);
}
.cbody .sh-dom {
  color: var(--text-0);
}
.cbody .sh-path {
  font-size: 12px;
  color: var(--text-3);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.assign {
  table-layout: fixed;
}
.assign td {
  height: 56px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.full {
  width: 100%;
}
.nocover :deep(.el-select__selected-item) {
  color: var(--warning);
}
.fixed {
  table-layout: fixed;
}
.fixed td {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.fixed td :deep(.st-sub),
.fixed td .sub {
  overflow: hidden;
  text-overflow: ellipsis;
}
td.nw {
  white-space: nowrap;
}
td.warn {
  color: var(--warning);
}
.tag {
  margin-left: 6px;
}
.detail {
  margin-top: 16px;
}
.kv-text {
  font-size: 13px;
  color: var(--text-1);
  line-height: 1.8;
}
.muted {
  color: var(--text-3);
}
.impact {
  margin-top: 12px;
  font-size: 13px;
  line-height: 1.8;
  color: var(--text-1);
}
.impact .mono {
  color: var(--text-0);
}
.impact.bad div:first-child {
  color: var(--danger);
}

/* —— 手机 —— */
.mtools {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 0 0 12px;
}
.mtools .pills {
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
}
.mtools .pills span {
  height: 30px;
  line-height: 30px;
  font-size: 13px;
  border-radius: 15px;
  background: var(--panel);
  flex: none;
}
.mtools .pills span.on {
  background: var(--primary);
}
.mtools .btn {
  flex: none;
}
.mnote {
  margin: 4px 4px 0;
  font-size: 13px;
  line-height: 1.6;
  color: var(--text-3);
}
html.m .clist {
  gap: 10px;
}
.mcert {
  padding: 14px 16px 0;
  cursor: pointer;
}
.al {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.life {
  margin-top: 14px;
}
.lt {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}
.lt b {
  font-size: 26px;
  font-weight: 600;
  line-height: 1;
  color: var(--text-0);
}
.lt b.warn {
  color: var(--warning);
}
.lt b.error {
  color: var(--danger);
}
.lt span {
  font-size: 13px;
  color: var(--text-2);
  white-space: nowrap;
}
.lt em {
  margin-left: auto;
  font-style: normal;
  font-size: 12px;
  color: var(--text-3);
}
.lbar {
  height: 4px;
  margin-top: 10px;
  border-radius: 2px;
  background: var(--fill);
  overflow: hidden;
}
.lbar i {
  display: block;
  height: 100%;
  border-radius: 2px;
  background: var(--success);
}
.lbar i.warn {
  background: var(--warning);
}
.lbar i.error {
  background: var(--danger);
}
.mstate {
  margin-top: 12px;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--primary-bg);
  font-size: 14px;
}
.mstate.error {
  background: var(--danger-bg);
}
.mstate small {
  display: block;
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-2);
  overflow-wrap: anywhere;
}
.mc-f .nw {
  flex: none;
}
.acc {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin-top: 14px;
}
.ak {
  font-size: 12px;
  color: var(--text-3);
  margin-right: 2px;
}
.stag {
  font-size: 13px;
  padding: 3px 10px;
  border-radius: 12px;
  background: var(--app);
  color: var(--text-1);
}
.mclient.off > * {
  opacity: 0.5;
}
.mc.mcred {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 16px;
  cursor: pointer;
}
.pv {
  margin-left: 8px;
  font-size: 12px;
  font-weight: 400;
  color: var(--text-3);
}
.cr {
  flex: none;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 4px;
}
.cr small {
  font-size: 12px;
  color: var(--text-3);
}
html.m .ci,
html.m .ci.sel {
  background: var(--panel);
  border: 0;
  border-radius: 14px;
}
html.m .cbody {
  grid-template-columns: 84px 1fr;
  margin: 0 16px;
  padding: 10px 0 14px;
  border-top: 1px solid var(--divider);
  font-size: 14px;
}
html.m .cbody .sh-list {
  grid-template-columns: 16px 1fr auto;
}
html.m .cbody .sh-path {
  display: none;
}
html.m .cbody .root {
  flex-wrap: wrap;
}
html.m .assign thead {
  display: none;
}
html.m .assign,
html.m .assign tbody,
html.m .assign tr,
html.m .assign td {
  display: block;
  width: 100%;
}
html.m .assign tr {
  padding: 10px 0;
  border-bottom: 1px solid var(--divider);
}
html.m .assign td {
  height: auto;
  border: 0;
  padding: 4px 0;
  white-space: normal;
}
html.m .p12 {
  grid-template-columns: 56px 1fr;
}
html.m .p12 .v {
  flex-wrap: wrap;
}
</style>
