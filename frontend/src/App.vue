<script setup lang="ts">
import { computed, onMounted } from 'vue'
import Icon from './components/Icon.vue'
import type { IconName } from './components/icons'
import CertDialog from './dialogs/CertDialog.vue'
import UpdateDialog from './dialogs/UpdateDialog.vue'
import SiteDialog from './dialogs/SiteDialog.vue'
import { T } from './i18n'
import About from './pages/About.vue'
import Certs from './pages/Certs.vue'
import Home from './pages/Home.vue'
import Logs from './pages/Logs.vue'
import More from './pages/More.vue'
import Settings from './pages/Settings.vue'
import Sites from './pages/Sites.vue'
import { api } from './api'
import { checkUpdate, setArch, update } from './lib/update'
import { mobile } from './lib/mobile'
import { clientAlerts, data, goTab, loadAll, page, type Page } from './store'

onMounted(() => {
  loadAll()
  api
    .version()
    .then((v) => {
      setArch(v.arch)
      update.store = v.channel === 'store'
      checkUpdate(v.version, false)
    })
    .catch(() => {})
})

const certIssues = computed(() => data.certs.filter((c) => c.state === 'failed' || c.state === 'expiring' || c.state === 'expired').length + clientAlerts.value.length)

const navs: { page: Page; icon: IconName; gapBefore?: boolean }[] = [
  { page: 'home', icon: 'home' },
  { page: 'sites', icon: 'site' },
  { page: 'certs', icon: 'cert' },
  { page: 'settings', icon: 'settings', gapBefore: true },
  { page: 'logs', icon: 'log' },
  { page: 'about', icon: 'info' },
]

const views = { home: Home, sites: Sites, certs: Certs, settings: Settings, logs: Logs, about: About, more: More }

// 手机布局：底部四个标签，最后一个是“设置”（页面 more）：设置项和关于平铺在一页上，日志从这里进
const mtabs: { page: Page; icon: IconName; label: string }[] = [
  { page: 'home', icon: 'home', label: T.nav.home },
  { page: 'sites', icon: 'site', label: T.nav.sites },
  { page: 'certs', icon: 'cert', label: T.nav.certs },
  { page: 'more', icon: 'settings', label: T.nav.more },
]
const mpage = computed<Page>(() => (page.value === 'settings' || page.value === 'about' ? 'more' : page.value))
// 桌面布局没有 more 页，窗口变宽时换成设置
const dpage = computed<Page>(() => (page.value === 'more' ? 'settings' : page.value))
const mtabOf = (p: Page): Page => (p === 'logs' ? 'more' : p)
</script>

<template>
  <div v-if="mobile" class="mapp">
    <main class="mmain">
      <div v-if="data.error" class="state">
        <div class="banner err"><span class="bi">!</span><span>{{ T.common.loadFailed }}：{{ data.error }}</span><button class="btn sm" @click="loadAll">{{ T.common.retry }}</button></div>
      </div>
      <div v-else-if="!data.loaded" class="state muted">{{ T.common.loading }}</div>
      <component :is="views[mpage]" v-else />
    </main>
    <nav class="mtab">
      <div v-for="t in mtabs" :key="t.page" :class="{ on: mtabOf(mpage) === t.page }" @click="goTab(t.page)">
        <Icon :name="t.icon" />
        <span>{{ t.label }}</span>
        <em v-if="t.page === 'certs' && certIssues" class="badge">{{ certIssues }}</em>
        <em v-if="t.page === 'more' && update.check.s === 'new'" class="badge dot" />
      </div>
    </nav>
    <SiteDialog />
    <CertDialog />
    <UpdateDialog />
  </div>
  <div v-else class="app">
    <aside class="side">
      <template v-for="n in navs" :key="n.page">
        <div v-if="n.gapBefore" class="gap" />
        <div class="nav" :class="{ on: page === n.page }" @click="page = n.page">
          <Icon :name="n.icon" />
          <span>{{ T.nav[n.page] }}</span>
          <em v-if="n.page === 'sites' && data.sites.length" class="cnt">{{ data.sites.length }}</em>
          <em v-if="n.page === 'certs' && certIssues" class="cnt bad">{{ T.nav.certsNeed(certIssues) }}</em>
          <em v-else-if="n.page === 'certs' && data.certs.length" class="cnt">{{ data.certs.length }}</em>
          <em v-if="n.page === 'about' && update.check.s === 'new'" class="cnt new" @click.stop="update.dialog = true">{{ T.nav.newVersion }}</em>
        </div>
      </template>
      <div v-if="data.status" class="foot">
        <span class="dot" :class="{ off: !data.status.running }" />
        <span class="ft" :title="T.service.footerTitle(data.status.ports)">{{ data.status.running ? T.service.footer(data.status.ports.length) : T.service.stopped }}</span>
      </div>
    </aside>

    <main class="panel">
      <div v-if="data.error" class="state">
        <div class="banner err"><span class="bi">!</span><span>{{ T.common.loadFailed }}：{{ data.error }}</span><button class="btn sm" @click="loadAll">{{ T.common.retry }}</button></div>
      </div>
      <div v-else-if="!data.loaded" class="state muted">{{ T.common.loading }}</div>
      <component :is="views[dpage]" v-else />
    </main>

    <SiteDialog />
    <CertDialog />
    <UpdateDialog />
  </div>
</template>

<style scoped>
/* 和 fnOS 自带应用一致：内容区紧贴标题栏，右边和底边留 8px */
.app {
  height: 100%;
  display: flex;
  min-height: 0;
}
.side {
  width: 220px;
  flex: none;
  padding: 0 8px 8px;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.nav {
  height: 36px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px;
  border-radius: 6px;
  cursor: pointer;
  color: var(--text-1);
  font-weight: 500;
  user-select: none;
}
.nav:hover {
  background: var(--hover);
}
.nav.on {
  background: var(--nav-on);
  color: var(--primary);
}
.cnt {
  font-style: normal;
  margin-left: auto;
  font-size: 12px;
  color: var(--text-3);
  font-weight: 400;
}
.cnt.bad {
  color: var(--danger);
}
.cnt.new {
  padding: 0 8px;
  border-radius: 9px;
  line-height: 18px;
  background: var(--primary-bg);
  color: var(--primary);
  cursor: pointer;
}
.gap {
  height: 12px;
}
.foot {
  margin-top: auto;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px;
  color: var(--text-2);
  font-size: 13px;
}
.ft {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.dot {
  flex: none;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--success);
}
.dot.off {
  background: var(--text-3);
}
.panel {
  flex: 1;
  min-width: 0;
  margin: 0 8px 8px 0;
  background: var(--panel);
  border-radius: 12px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.state {
  padding: 28px;
}

/* —— 手机布局 —— */
.mapp {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--app);
}
.mmain {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  -webkit-overflow-scrolling: touch;
  /* 上面不留内边距，否则吸顶的标签上方会露出滚动的内容；页面顶部的间距由页面自己留 */
  padding: 0 12px 20px;
  scrollbar-width: none;
  padding-left: calc(12px + env(safe-area-inset-left));
  padding-right: calc(12px + env(safe-area-inset-right));
}
.mmain .state {
  padding: 16px 4px;
}
.mtab {
  flex: none;
  display: flex;
  background: var(--panel);
  border-top: 1px solid var(--divider);
  padding-bottom: env(safe-area-inset-bottom);
}
.mtab > div {
  flex: 1;
  height: 56px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 3px;
  font-size: 11px;
  color: var(--text-2);
  position: relative;
  cursor: pointer;
  user-select: none;
}
.mtab > div.on {
  color: var(--primary);
  font-weight: 600;
}
.mtab .icon {
  width: 22px;
  height: 22px;
}
.mtab .badge {
  position: absolute;
  top: 5px;
  left: calc(50% + 6px);
  min-width: 16px;
  padding: 0 5px;
  border-radius: 8px;
  background: var(--danger);
  color: #fff;
  font-size: 10px;
  font-style: normal;
  font-weight: 400;
  line-height: 16px;
  text-align: center;
}
.mtab .badge.dot {
  min-width: 0;
  width: 8px;
  height: 8px;
  padding: 0;
  left: calc(50% + 8px);
  top: 8px;
}
.muted {
  color: var(--text-3);
}
</style>
