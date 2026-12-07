<script setup lang="ts">
import { computed } from 'vue'
import Status from '../components/Status.vue'
import Icon from '../components/Icon.vue'
import type { IconName } from '../components/icons'
import LogItem from '../components/LogItem.vue'
import Empty from '../components/Empty.vue'
import { T } from '../i18n'
import { daysLeft } from '../lib/cert'
import type { Dot } from '../lib/view'
import { fmtShort, siteStatus } from '../lib/view'
import { mobile } from '../lib/mobile'
import { certTab, clientAlerts, data, go, goDeeper, openCert, openSite } from '../store'

const H = T.home
const firstRun = computed(() => !data.sites.length && !data.certs.length)

const siteStats = computed(() => {
  let ok = 0,
    bad = 0,
    warn = 0,
    off = 0
  for (const s of data.sites) {
    const d = siteStatus(s).dot
    if (!s.enabled) off++
    else if (d === 'ok') ok++
    else if (d === 'error') bad++
    else warn++
  }
  return { ok, bad, warn, off }
})

const certStats = computed(() => ({
  failed: data.certs.filter((c) => c.state === 'failed' || c.state === 'expired').length,
  expiring: data.certs.filter((c) => c.state === 'expiring').length,
  pending: data.certs.filter((c) => c.state === 'pending').length,
}))

interface Todo {
  key: string
  dot: Dot
  title: string
  sub: string
  action: string
  act: () => void
  // 手机卡片：对象做标题，问题带颜色，说明放第三行
  icon: IconName
  obj: string
  prob: string
  detail?: string
}

// 需要人动手的事：签发失败、没有证书覆盖、导入证书快到期、目录无读权限、端口被占用
const todos = computed<Todo[]>(() => {
  const out: Todo[] = []
  const toCerts = () => {
    certTab.value = 'certs'
    go('certs')
  }
  for (const c of data.certs) {
    const cert = { icon: 'cert' as const, obj: c.names[0], act: toCerts }
    if (c.state === 'failed') out.push({ ...cert, key: c.id, dot: 'error', title: H.tCertFailed(c.names[0]), sub: c.error ? `${c.error} · ${H.tCertFailedSub(c.sites.length)}` : H.tCertFailedSub(c.sites.length), action: H.handle, prob: H.pCertFailed, detail: c.error })
    if (c.state === 'expired') out.push({ ...cert, key: c.id, dot: 'error', title: H.tCertExpired(c.names[0]), sub: H.tCertExpiringSub, action: H.view, prob: H.pCertExpired, detail: H.tCertExpiringSub })
    if (c.state === 'expiring') out.push({ ...cert, key: c.id, dot: 'warn', title: H.tCertExpiring(c.names[0], daysLeft(c.not_after) ?? 0), sub: H.tCertExpiringSub, action: H.view, prob: H.pExpiring(daysLeft(c.not_after) ?? 0), detail: H.tCertExpiringSub })
  }
  const toClients = () => {
    certTab.value = 'clients'
    go('certs')
  }
  for (const c of clientAlerts.value) {
    const cl = { icon: 'license' as const, obj: c.name, act: toClients, action: H.view }
    if (c.state === 'expired') out.push({ ...cl, key: c.id, dot: 'error', title: H.tClientExpired(c.name), sub: H.tClientExpiredSub, prob: H.pClientExpired, detail: H.tClientExpiredSub })
    else out.push({ ...cl, key: c.id, dot: 'warn', title: H.tClientExpiring(c.name, daysLeft(c.not_after) ?? 0), sub: H.tClientSub, prob: H.pClientExpiring(daysLeft(c.not_after) ?? 0), detail: H.tClientSub })
  }
  for (const s of data.sites) {
    if (!s.enabled) continue
    for (const i of s.issues) {
      const site = { icon: (s.kind === 'dir' ? 'static' : 'proxy') as IconName, obj: s.name || s.host }
      if (i.code === 'no_cert') out.push({ ...site, key: s.id + i.code, dot: 'error', title: H.tNoCert(s.host), sub: H.tNoCertSub, action: H.apply, act: () => openCert([s.host]), prob: H.pNoCert, detail: H.tNoCertSub })
      if (i.code === 'dir_denied') out.push({ ...site, key: s.id + i.code, dot: 'warn', title: H.tDir(s.host), sub: s.dir, action: H.view, act: () => openSite(s.id), prob: H.pDir, detail: s.dir })
      if (i.code === 'port_busy') out.push({ ...site, key: s.id + i.code, dot: 'error', title: H.tPort(s.host, i.port), sub: H.tPortSub, action: H.view, act: () => openSite(s.id), prob: H.pPort(i.port), detail: H.tPortSub })
    }
  }
  return out
})

const events = computed(() => data.logs.slice(0, mobile.value ? 5 : 10))
// 手机顶部：最重要的是有没有要处理的事；有错误用红色，只有提示用橙色
const todoTone = computed(() => (todos.value.some((t) => t.dot === 'error') ? 'error' : todos.value.length ? 'warn' : 'ok'))
const toCerts = () => {
  certTab.value = 'certs'
  go('certs')
}
</script>

<template>
  <section class="page">
    <!-- 手机：顶部是“几项需要处理/一切正常”和服务状态，站点、证书是两个入口，下面是待处理和最近动态 -->
    <div v-if="!firstRun && mobile" class="mhome">
      <div class="mc hero">
        <template v-if="data.status?.error || !data.status?.running">
          <div class="hv error">{{ T.service.stopped }}</div>
          <div class="hs">{{ data.status?.error }}</div>
        </template>
        <template v-else>
          <div class="hv" :class="todoTone">
            <template v-if="todos.length"><b>{{ todos.length }}</b>{{ H.heroTodo }}</template>
            <template v-else><Icon name="check" />{{ H.heroOk }}</template>
          </div>
          <div class="hs ms"><Status dot="ok" :text="T.service.running" /> · {{ T.service.listening(data.status.ports) }}</div>
        </template>
      </div>
      <div class="tiles">
        <div class="mc tile" @click="go('sites')">
          <div class="tt"><Icon name="site" /><span>{{ H.statSites }}</span><b>{{ data.sites.length }}</b></div>
          <div class="ts">
            <span class="ok">{{ H.siteOk(siteStats.ok) }}</span>
            <template v-if="siteStats.bad"> · <span class="bad">{{ H.siteBad(siteStats.bad) }}</span></template>
            <template v-if="siteStats.warn"> · <span class="warn">{{ H.siteWarn(siteStats.warn) }}</span></template>
            <template v-if="siteStats.off"> · <span>{{ H.siteOff(siteStats.off) }}</span></template>
          </div>
        </div>
        <div class="mc tile" @click="toCerts">
          <div class="tt"><Icon name="cert" /><span>{{ H.statCerts }}</span><b>{{ data.certs.length }}</b></div>
          <div class="ts">
            <template v-if="certStats.failed || certStats.expiring || certStats.pending">
              <span v-if="certStats.failed" class="bad">{{ H.certFailed(certStats.failed) }}</span>
              <template v-if="certStats.expiring"><template v-if="certStats.failed"> · </template><span class="warn">{{ H.certExpiring(certStats.expiring) }}</span></template>
              <template v-if="certStats.pending"><template v-if="certStats.failed || certStats.expiring"> · </template><span>{{ H.certPending(certStats.pending) }}</span></template>
            </template>
            <template v-else>{{ data.certs.length ? H.certAllOk : H.noCert }}</template>
          </div>
        </div>
      </div>
      <template v-if="todos.length">
        <div class="mgt">{{ H.todo }}</div>
        <div class="mc mlist">
          <div v-for="t in todos" :key="t.key" class="td" @click="t.act">
            <span class="mic"><Icon :name="t.icon" /></span>
            <div class="mmid">
              <div class="mh">{{ t.obj }}</div>
              <div class="tp" :class="t.dot">{{ t.prob }}</div>
              <div v-if="t.detail" class="tdd">{{ t.detail }}</div>
            </div>
            <span class="ta">{{ t.action }}<Icon name="right" /></span>
          </div>
        </div>
      </template>
      <div class="mgt row">{{ H.events }}<a href="#" @click.prevent="goDeeper('logs')">{{ H.allLogs }}<Icon name="right" /></a></div>
      <div class="mc mlist">
        <LogItem v-for="(e, i) in events" :key="i" :entry="e" :time="fmtShort(e.time)" clamp />
        <div v-if="!events.length" class="none">{{ H.noEvents }}</div>
      </div>
    </div>
    <div v-else-if="!firstRun" class="scroll home">
      <div class="stats">
        <div class="card stat">
          <div class="k">{{ H.statService }}</div>
          <div class="v"><Status :dot="data.status?.error ? 'error' : data.status?.running ? 'ok' : 'off'" :text="data.status?.running ? T.service.running : T.service.stopped" /></div>
          <div v-if="data.status?.error" class="s one err" :title="data.status.error">{{ data.status.error }}</div>
          <div v-else class="s one" :title="T.service.listening(data.status?.ports ?? [])">{{ T.service.listening(data.status?.ports ?? []) }}</div>
        </div>
        <div class="card stat go" @click="go('sites')">
          <div class="k">{{ H.statSites }}</div>
          <div class="v">{{ data.sites.length }}</div>
          <div class="s">
            <span class="ok">{{ H.siteOk(siteStats.ok) }}</span>
            <template v-if="siteStats.bad"> · <span class="bad">{{ H.siteBad(siteStats.bad) }}</span></template>
            <template v-if="siteStats.warn"> · <span class="warn">{{ H.siteWarn(siteStats.warn) }}</span></template>
            <template v-if="siteStats.off"> · {{ H.siteOff(siteStats.off) }}</template>
          </div>
        </div>
        <div class="card stat go" @click="(certTab = 'certs'), go('certs')">
          <div class="k">{{ H.statCerts }}</div>
          <div class="v">{{ data.certs.length }}</div>
          <div class="s">
            <template v-if="certStats.failed || certStats.expiring || certStats.pending">
              <span v-if="certStats.failed" class="bad">{{ H.certFailed(certStats.failed) }}</span>
              <template v-if="certStats.expiring"><template v-if="certStats.failed"> · </template><span class="warn">{{ H.certExpiring(certStats.expiring) }}</span></template>
              <template v-if="certStats.pending"><template v-if="certStats.failed || certStats.expiring"> · </template>{{ H.certPending(certStats.pending) }}</template>
            </template>
            <template v-else>{{ data.certs.length ? H.certAllOk : H.noCert }}</template>
          </div>
        </div>
      </div>
      <div class="two">
        <div class="card">
          <div class="ch">{{ H.todo }}<em v-if="todos.length">{{ todos.length }}</em></div>
          <div class="body">
          <div v-for="t in todos" :key="t.key" class="todo">
            <Status :dot="t.dot" />
            <div class="tx">
              <b>{{ t.title }}</b>
              <small>{{ t.sub }}</small>
            </div>
            <button class="btn sm" @click="t.act">{{ t.action }}</button>
          </div>
          <div v-if="!todos.length" class="none">{{ H.todoNone }}</div>
          </div>
        </div>
        <div class="card">
          <div class="ch">{{ H.events }}<a href="#" @click.prevent="mobile ? goDeeper('logs') : go('logs')">{{ H.allLogs }}<template v-if="mobile"> ›</template></a></div>
          <div class="body">
          <div v-for="(e, i) in events" :key="i" class="evt">
            <span class="m" :class="{ bad: e.level === 'error', warn: e.level === 'warn' }" :title="e.message">{{ e.message }}</span>
            <span class="t">{{ fmtShort(e.time) }}</span>
          </div>
          <div v-if="!events.length" class="none">{{ H.noEvents }}</div>
          </div>
        </div>
      </div>
    </div>

    <Empty v-else icon="home" :title="H.welcome" :desc="H.welcomeDesc">
      <div class="flow">
        <div class="card">
          <b>{{ H.step1 }}</b>{{ H.step1Desc }}
          <button class="btn pri" @click="openCert()">{{ H.addCert }}</button>
        </div>
        <div class="card">
          <b>{{ H.step2 }}</b>{{ H.step2Desc }}
          <button class="btn" @click="openSite()">{{ H.addSite }}</button>
        </div>
        <div class="card">
          <b>{{ H.step3 }}</b>{{ H.step3Desc }}
        </div>
      </div>
    </Empty>
  </section>
</template>

<style scoped>
/* 概览不整页滚动：上面三张卡片固定，下面两张卡片填满剩余高度，列表在卡片内部滚动 */
.home {
  padding-top: 20px;
  display: flex;
  flex-direction: column;
}
.stats {
  flex: none;
}
.stats {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 14px;
  margin-bottom: 14px;
}
.stat .k {
  font-size: 13px;
  color: var(--text-2);
}
.stat .v {
  font-size: 26px;
  font-weight: 600;
  margin: 10px 0 6px;
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 36px;
}
.stat .v :deep(.st) {
  color: var(--text-0);
}
.stat .v :deep(.st::before) {
  width: 10px;
  height: 10px;
}
.stat .s {
  font-size: 12px;
  color: var(--text-3);
  line-height: 1.7;
}
.stat .s.one {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.stat .s.err {
  color: var(--danger);
}
.stat.go {
  cursor: pointer;
}
.stat.go:hover {
  background: var(--hover);
}
.ok {
  color: var(--success);
}
.bad {
  color: var(--danger);
}
.warn {
  color: var(--warning);
}
.two {
  flex: 1;
  min-height: 220px;
  display: grid;
  grid-template-columns: 1fr 1fr;
  grid-template-rows: minmax(0, 1fr);
  gap: 14px;
}
.two > .card {
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding-bottom: 8px;
}
.body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  margin-right: -10px;
  padding-right: 10px;
}
.two > .card {
  min-width: 0;
}
.ch {
  flex: none;
  display: flex;
  align-items: center;
  font-weight: 600;
  margin-bottom: 12px;
  color: var(--text-0);
}
.ch em {
  font-style: normal;
  font-weight: 400;
  font-size: 12px;
  color: var(--danger);
  margin-left: 6px;
}
.ch a {
  margin-left: auto;
  font-weight: 400;
  font-size: 12px;
}
.todo {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 13px 0;
  border-top: 1px solid var(--divider);
}
.todo .tx {
  min-width: 0;
  flex: 1;
}
.todo b {
  display: block;
  font-weight: 500;
  font-size: 13px;
  color: var(--text-0);
}
.todo small {
  color: var(--text-3);
  font-size: 12px;
  display: block;
  margin-top: 3px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.todo .btn {
  flex: none;
}
.evt {
  padding: 10px 0;
  border-top: 1px solid var(--divider);
  font-size: 13px;
  color: var(--text-1);
  line-height: 1.5;
}
.evt .m {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  overflow-wrap: anywhere;
}
.evt .t {
  display: block;
  margin-top: 2px;
  color: var(--text-3);
  font-size: 12px;
}
.none {
  padding: 13px 0;
  border-top: 1px solid var(--divider);
  font-size: 13px;
  color: var(--text-3);
}
.flow {
  display: flex;
  gap: 8px;
}
.flow .card {
  width: 220px;
  text-align: left;
  font-size: 12px;
  color: var(--text-3);
  display: flex;
  flex-direction: column;
  gap: 6px;
  line-height: 1.6;
}
.flow .card b {
  color: var(--text-0);
  font-size: 14px;
}
.flow .card .btn {
  align-self: flex-start;
  margin-top: 4px;
}

/* —— 手机 —— */
.mc.hero {
  padding: 18px 16px 16px;
}
.hv {
  display: flex;
  align-items: baseline;
  gap: 6px;
  font-size: 18px;
  font-weight: 600;
  color: var(--text-0);
}
.hv b {
  font-size: 34px;
  line-height: 1;
}
.hv.error b,
.hv.error {
  color: var(--danger);
}
.hv.warn b {
  color: var(--warning);
}
.hv.ok {
  align-items: center;
  font-size: 24px;
}
.hv.ok .icon {
  width: 26px;
  height: 26px;
  color: var(--success);
}
.hs.ms {
  margin-top: 10px;
  font-size: 13px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.hs :deep(.st) {
  color: var(--text-2);
}
.ts > span {
  white-space: nowrap;
}
.tiles {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.mc.tile {
  margin: 0;
  padding: 14px 16px;
  cursor: pointer;
}
.mc.tile:active {
  background: var(--hover);
}
.tt {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 14px;
  color: var(--text-2);
}
.tt b {
  margin-left: auto;
  font-size: 22px;
  font-weight: 600;
  color: var(--text-0);
}
.ts {
  margin-top: 8px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-3);
}
.mgt.row {
  display: flex;
  align-items: center;
}
.mgt.row a {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  font-size: 13px;
}
.mc.mlist {
  padding: 0 16px;
}
.td {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 0;
  cursor: pointer;
}
.td + .td {
  border-top: 1px solid var(--divider);
}
.tp {
  margin-top: 3px;
  font-size: 13px;
}
.tp.error {
  color: var(--danger);
}
.tp.warn {
  color: var(--warning);
}
.tdd {
  margin-top: 3px;
  font-size: 12px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.ta {
  flex: none;
  display: inline-flex;
  align-items: center;
  font-size: 13px;
  color: var(--primary);
}
.mlist .none {
  border: 0;
}
html.m .flow {
  flex-direction: column;
  width: 100%;
}
html.m .flow .card {
  width: 100%;
}
</style>
