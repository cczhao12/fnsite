<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type Site } from '../api'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import Status from '../components/Status.vue'
import Toggle from '../components/Toggle.vue'
import { T } from '../i18n'
import { siteAddr, siteBad, siteStatus, siteUrl } from '../lib/view'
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
</script>

<template>
  <section class="page">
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
                  <Icon :name="s.kind === 'proxy' ? 'proxy' : 'folder'" class="ti" />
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
/* 停用的行只淡化内容，不淡化单元格本身，否则悬停背景会深浅不一 */
tr.off td:not(.en) > * {
  opacity: 0.45;
}
</style>
