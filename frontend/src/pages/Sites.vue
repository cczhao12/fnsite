<script setup lang="ts">
import { ElMessageBox } from 'element-plus'
import { computed, ref } from 'vue'
import { api, type Site } from '../api'
import ActionSheet, { type Act } from '../components/ActionSheet.vue'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import Status from '../components/Status.vue'
import Toggle from '../components/Toggle.vue'
import { T } from '../i18n'
import { siteAddr, siteBad, siteStatus, siteUrl } from '../lib/view'
import { mobile } from '../lib/mobile'
import { redirectFromPort } from '../lib/validate'
import type { Site as SiteT } from '../api'

// 列表里说明 HTTP 跳转：显示用户会输入的那个 http:// 地址
function redirectNote(s: SiteT): string {
  if (s.proto !== 'https' || !s.redirect) return ''
  const from = redirectFromPort(s) || s.port
  return T.sites.redirectFrom(siteAddr({ proto: 'http', host: s.host, port: from }))
}
import { data, openCert, openSite, refresh, run } from '../store'

const filter = ref<'all' | 'bad' | 'off'>('all')
const q = ref('')

const counts = computed(() => ({
  all: data.sites.length,
  bad: data.sites.filter(siteBad).length,
  off: data.sites.filter((s) => !s.enabled).length,
}))

const rows = computed(() => {
  const k = q.value.trim().toLowerCase()
  return data.sites
    .filter((s) => (filter.value === 'bad' ? siteBad(s) : filter.value === 'off' ? !s.enabled : true))
    .filter((s) => !k || [s.name, s.host, s.upstream, s.dir].some((v) => v.toLowerCase().includes(k)))
    .map((s) => ({ s, st: siteStatus(s) }))
})

async function toggle(s: Site, v: boolean) {
  if (await run(() => api.setSiteEnabled(s.id, v), v ? T.sites.enabledOn(s.host) : T.sites.enabledOff(s.host))) await refresh()
}

// —— 手机布局：点卡片弹出操作面板 ——
const actId = ref('')
const actSite = computed(() => data.sites.find((s) => s.id === actId.value))
const actOpen = ref(false)
function showActs(s: Site) {
  actId.value = s.id
  actOpen.value = true
}
const tiles = computed<Act[]>(() => {
  const s = actSite.value
  if (!s) return []
  return [
    { label: T.sites.mOpen, icon: 'open', act: () => window.open(siteUrl(s), '_blank', 'noopener'), disabled: !s.enabled },
    s.enabled ? { label: T.sites.mDisable, icon: 'pause', act: () => toggle(s, false) } : { label: T.sites.mEnable, icon: 'play', act: () => toggle(s, true) },
    { label: T.common.edit, icon: 'edit', act: () => openSite(s.id) },
  ]
})
const acts = computed<Act[]>(() => {
  const s = actSite.value
  return s ? [{ label: T.common.delete, icon: 'trash', danger: true, act: () => remove(s) }] : []
})
async function remove(s: Site) {
  try {
    await ElMessageBox.confirm(T.siteDlg.removeConfirm(s.host), T.siteDlg.removeTitle, {
      confirmButtonText: T.common.delete,
      cancelButtonText: T.common.cancel,
      confirmButtonClass: 'el-button--danger',
      type: 'warning',
    })
  } catch {
    return
  }
  if (await run(() => api.deleteSite(s.id), T.common.deleted)) await refresh()
}
const target = (s: Site) => (s.kind === 'proxy' ? s.upstream : s.dir)
// 卡片底部的次要信息：类型、HTTP 跳转、mTLS
const extra = (s: Site) => [s.kind === 'proxy' ? T.sites.proxy : T.sites.dir, s.proto === 'https' && s.redirect ? T.siteDlg.redirect : '', s.proto === 'https' && s.mtls ? 'mTLS' : ''].filter(Boolean).join(' · ')
</script>

<template>
  <section v-if="mobile" class="page fabp">
    <template v-if="data.sites.length">
      <div class="mtabs">
        <span :class="{ on: filter === 'all' }" @click="filter = 'all'">{{ T.sites.tabAll(counts.all) }}</span>
        <span :class="{ on: filter === 'bad' }" @click="filter = 'bad'">{{ T.sites.tabBad(counts.bad) }}</span>
        <span :class="{ on: filter === 'off' }" @click="filter = 'off'">{{ T.sites.tabOff(counts.off) }}</span>
      </div>
      <input v-model="q" class="search msearch" type="search" :placeholder="T.sites.search" />
      <!-- 卡片三层：图标/名称/状态/⋯，重点是访问地址 → 目的地，下面是次要信息 -->
      <div v-for="{ s, st } in rows" :key="s.id" class="mc sc" :class="{ off: !s.enabled }" @click="showActs(s)">
        <div class="mc-h line">
          <span class="mic"><Icon :name="s.kind === 'proxy' ? 'proxy' : 'static'" /></span>
          <div class="mmid">
            <div class="mh">{{ s.name || s.host }}</div>
            <div class="ms"><Status :dot="st.dot" :text="st.text" /><span v-if="st.sub" :class="st.subTone"> · {{ st.sub }}</span></div>
          </div>
          <button class="mdots" type="button" :aria-label="T.common.more" @click.stop="showActs(s)"><Icon name="more" /></button>
        </div>
        <div class="route">
          <div class="u1">{{ siteAddr(s) }}</div>
          <div class="u2"><Icon name="arrow" /><span class="mono">{{ target(s) }}</span></div>
        </div>
        <div class="mc-f">
          <span>{{ extra(s) }}</span>
          <a v-if="st.apply" href="#" @click.stop.prevent="openCert([s.host])">{{ T.siteStatus.apply }}</a>
        </div>
      </div>
      <Empty v-if="!rows.length" icon="site" :title="T.sites.noMatch" />
    </template>
    <Empty v-else icon="site" :title="T.sites.empty" :desc="T.sites.emptyDesc">
      <button class="btn" @click="openCert()">{{ T.sites.emptyCert }}</button>
    </Empty>
    <button class="mfab" type="button" :aria-label="T.sites.add" @click="openSite()"><Icon name="plus" /></button>
    <ActionSheet :open="actOpen" :icon="actSite?.kind === 'dir' ? 'static' : 'proxy'" :title="actSite ? siteAddr(actSite) : ''" :tiles="tiles" :rows="acts" @close="actOpen = false">
      <template v-if="actSite" #sub>
        <Status :dot="siteStatus(actSite).dot" :text="siteStatus(actSite).text" /><template v-if="actSite.name"> · {{ actSite.name }}</template> · {{ target(actSite) }}
      </template>
    </ActionSheet>
  </section>
  <section v-else class="page">
    <template v-if="data.sites.length">
      <div class="bar">
        <button class="btn" @click="openSite()"><Icon name="plus" />{{ T.sites.add }}</button>
        <div class="pills">
          <span :class="{ on: filter === 'all' }" @click="filter = 'all'">{{ T.sites.tabAll(counts.all) }}</span>
          <span :class="{ on: filter === 'bad' }" @click="filter = 'bad'">{{ T.sites.tabBad(counts.bad) }}</span>
          <span :class="{ on: filter === 'off' }" @click="filter = 'off'">{{ T.sites.tabOff(counts.off) }}</span>
        </div>
        <div class="r"><input v-model="q" class="search" :placeholder="T.sites.search" /></div>
      </div>
      <div class="scroll">
        <table class="tbl click stable">
          <colgroup>
            <col style="width: 33%" />
            <col style="width: 33%" />
            <col />
            <col style="width: 72px" />
          </colgroup>
          <thead>
            <tr>
              <th>{{ T.sites.colSite }}</th>
              <th>{{ T.sites.colTarget }}</th>
              <th>{{ T.sites.colStatus }}</th>
              <th style="text-align: right">{{ T.sites.colEnabled }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="{ s, st } in rows" :key="s.id" :class="{ off: !s.enabled }" @click="openSite(s.id)">
              <td class="site">
                <span class="dn">{{ siteAddr(s) }}</span>
                <a class="open" :href="siteUrl(s)" target="_blank" rel="noopener" :title="T.sites.open" @click.stop><Icon name="open" /></a>
                <span class="sub">{{ [s.name, redirectNote(s), s.proto === 'https' && s.mtls ? 'mTLS' : ''].filter(Boolean).join(' · ') || '\u00a0' }}</span>
              </td>
              <td class="to">
                <div class="tw">
                  <Icon :name="s.kind === 'proxy' ? 'proxy' : 'static'" class="ti" />
                  <div class="tx">
                    <span class="mono">{{ s.kind === 'proxy' ? s.upstream : s.dir }}</span>
                    <span class="sub">{{ s.kind === 'proxy' ? T.sites.proxy : T.sites.dir }}</span>
                  </div>
                </div>
              </td>
              <td>
                <Status :dot="st.dot" :text="st.text" :sub="st.sub" :sub-tone="st.subTone">
                  <template v-if="st.apply" #sub>
                    · <a href="#" @click.stop.prevent="openCert([s.host])">{{ T.siteStatus.apply }}</a>
                  </template>
                </Status>
              </td>
              <td class="en"><Toggle :model-value="s.enabled" :label="T.sites.colEnabled" @update:model-value="(v) => toggle(s, v)" /></td>
            </tr>
          </tbody>
        </table>
        <Empty v-if="!rows.length" icon="site" :title="T.sites.noMatch" />
      </div>
    </template>
    <Empty v-else icon="site" :title="T.sites.empty" :desc="T.sites.emptyDesc">
      <button class="btn" @click="openCert()">{{ T.sites.emptyCert }}</button>
      <button class="btn pri" @click="openSite()"><Icon name="plus" />{{ T.sites.add }}</button>
    </Empty>
  </section>
</template>

<style scoped>
.stable {
  table-layout: fixed;
}
.stable td {
  height: 64px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.dn {
  color: var(--text-0);
  font-weight: 500;
}
.open {
  color: var(--text-3);
  margin-left: 6px;
  display: inline-flex;
  vertical-align: -2px;
}
.open .icon {
  width: 13px;
  height: 13px;
}
.open:hover {
  color: var(--primary);
}
.site .sub,
.tx .sub {
  overflow: hidden;
  text-overflow: ellipsis;
}
.tw {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.ti {
  color: var(--text-3);
}
.tx {
  min-width: 0;
  overflow: hidden;
}
.tx .mono {
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  display: block;
}
.en {
  text-align: right;
}
/* —— 手机卡片 —— */
.sc {
  cursor: pointer;
}
.ms .warn {
  color: var(--warning);
}
.ms .error {
  color: var(--danger);
}
.route {
  padding: 12px 0 2px;
  min-width: 0;
}
.u1 {
  font-size: 16px;
  font-weight: 600;
  color: var(--text-0);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.u2 {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 6px;
  font-size: 15px;
  color: var(--text-1);
  min-width: 0;
}
.u2 .icon {
  color: var(--text-3);
}
.u2 span {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sc.off > * {
  opacity: 0.5;
}
/* 停用的行只淡化内容，不淡化单元格本身，否则悬停背景会深浅不一 */
tr.off td:not(.en) > * {
  opacity: 0.45;
}
</style>
