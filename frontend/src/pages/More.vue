<script setup lang="ts">
// 手机布局的“设置”标签页：应用信息、设置项、日志、关于、外部链接平铺在一页上。
// 设置项点开是一个只改这一项的面板；关于是只读面板（信和赞赏码）。
import { computed, onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import logo from '../assets/logo.svg'
import AboutLetter from '../components/AboutLetter.vue'
import Icon from '../components/Icon.vue'
import type { IconName } from '../components/icons'
import Modal from '../components/Modal.vue'
import { T } from '../i18n'
import RowsInput from '../components/RowsInput.vue'
import { emailErr, portErr, resolverErr, resolversErr } from '../lib/settings'
import { REPO_URL, checkUpdate, update } from '../lib/update'
import { data, errText, goDeeper, run } from '../store'

const S = T.settings
const A = T.about
const M = T.more

const version = ref('…')
const built = ref('')
onMounted(async () => {
  try {
    const v = await api.version()
    version.value = v.version
    built.value = v.built ? new Date(v.built).toLocaleString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) : ''
  } catch (e) {
    version.value = errText(e)
  }
})
const checkNow = () => checkUpdate(version.value, true)
// 检查更新单独一行：右边是结果，有新版本时点开更新说明，否则重新检查
const upText = computed(() => {
  const c = update.check
  if (c.s === 'checking') return A.checking
  if (c.s === 'new') return A.newVersion(c.pending[0].version)
  if (c.s === 'latest') return A.upToDate
  if (c.s === 'failed') return A.checkFailed
  return ''
})
function onUpdate() {
  if (update.check.s === 'checking') return
  if (update.check.s === 'new') update.dialog = true
  else checkNow()
}

type Key = 'http' | 'https' | 'resolvers' | 'email'
const fields: Record<Key, { label: string; help: string; numeric?: boolean; mono?: boolean; ph?: string; err: (v: string) => string }> = {
  http: { label: S.httpPort, help: S.httpPortHelp, numeric: true, mono: true, err: portErr },
  https: { label: S.httpsPort, help: S.httpsPortHelp, numeric: true, mono: true, err: portErr },
  resolvers: { label: S.resolvers, help: S.resolversHelp, mono: true, err: () => '' }, // 一项一项填，校验见 edErr
  email: { label: S.email, help: S.emailHelp, ph: S.emailPh, err: emailErr },
}
function current(k: Key): string {
  const s = data.settings
  if (!s) return ''
  return { http: String(s.default_http_port), https: String(s.default_https_port), resolvers: s.resolvers.join(', '), email: s.acme_email }[k]
}
// 行右边显示的值：DNS 服务器多时只显示第一个和个数
const shown = computed(() => {
  const s = data.settings
  return {
    http: current('http'),
    https: current('https'),
    resolvers: s ? M.resolvers(s.resolvers[0] ?? '', s.resolvers.length) : '',
    email: s?.acme_email || M.unset,
  }
})

const ed = reactive({ open: false, key: 'http' as Key, val: '', list: [] as string[], listErr: '', tried: false, saving: false })
const edErr = computed(() => (ed.key === 'resolvers' ? ed.listErr || resolversErr(ed.list) : fields[ed.key].err(ed.val)))
function openEdit(k: Key) {
  Object.assign(ed, { open: true, key: k, val: current(k), list: [...(data.settings?.resolvers ?? [])], listErr: '', tried: false })
}
async function saveEdit() {
  ed.tried = true
  const s = data.settings
  if (edErr.value || !s) return
  ed.saving = true
  const v = ed.val.trim()
  const ok = await run(async () => {
    data.settings = await api.saveSettings({
      default_http_port: ed.key === 'http' ? Number(v) : s.default_http_port,
      default_https_port: ed.key === 'https' ? Number(v) : s.default_https_port,
      resolvers: ed.key === 'resolvers' ? ed.list : s.resolvers,
      acme_email: ed.key === 'email' ? v : s.acme_email,
    })
  }, T.common.saved)
  ed.saving = false
  if (ok) ed.open = false
}

const aboutOpen = ref(false)

const links: { label: string; url: string; icon: IconName }[] = [
  { label: A.changelog, url: `${REPO_URL}/releases`, icon: 'notes' },
  { label: A.issue, url: `${REPO_URL}/issues`, icon: 'bug' },
  { label: A.star, url: REPO_URL, icon: 'star' },
]
</script>

<template>
  <section class="page">
    <!-- 上面只放应用信息（名称、版本、构建时间），检查更新是操作，放下面单独一行 -->
    <div class="mcard list">
      <div class="app">
        <img class="logo" :src="logo" alt="" />
        <div class="mmid">
          <div class="mh">{{ T.app.name }}</div>
          <div class="ms mono">{{ A.version(version) }}</div>
          <div v-if="built" class="ms">{{ A.built(built) }}</div>
        </div>
      </div>
      <div v-if="!update.store" class="li" @click="onUpdate">
        <span>{{ A.checkUpdate }}</span>
        <span class="v" :class="{ new: update.check.s === 'new' }">{{ upText }}</span>
        <Icon name="right" />
      </div>
    </div>

    <div class="mgt">{{ S.groupPorts }}</div>
    <div class="mcard list">
      <div class="li" @click="openEdit('http')"><span>{{ S.httpPort }}</span><span class="v mono">{{ shown.http }}</span><Icon name="right" /></div>
      <div class="li" @click="openEdit('https')"><span>{{ S.httpsPort }}</span><span class="v mono">{{ shown.https }}</span><Icon name="right" /></div>
    </div>

    <div class="mgt">{{ S.groupAcme }}</div>
    <div class="mcard list">
      <div class="li" @click="openEdit('resolvers')"><span>{{ S.resolvers }}</span><span class="v">{{ shown.resolvers }}</span><Icon name="right" /></div>
      <div class="li" @click="openEdit('email')"><span>{{ S.email }}</span><span class="v">{{ shown.email }}</span><Icon name="right" /></div>
    </div>

    <div class="mcard list sp">
      <div class="li" @click="goDeeper('logs')"><span>{{ T.nav.logs }}</span><span class="v" /><Icon name="right" /></div>
      <div class="li" @click="aboutOpen = true"><span>{{ T.nav.about }}</span><span class="v" /><Icon name="right" /></div>
    </div>

    <div class="mcard list">
      <a v-for="l in links" :key="l.label" class="li" :href="l.url" target="_blank" rel="noopener">
        <span>{{ l.label }}</span><span class="v" /><Icon name="external" />
      </a>
    </div>

    <!-- DNS 检查服务器可以有很多项，用固定高度的面板，加减时面板不变大小，列表在框里滚动 -->
    <Modal :open="ed.open" :title="fields[ed.key].label" :fixed="ed.key === 'resolvers'" @close="ed.open = false">
      <div class="ed" :class="{ full: ed.key === 'resolvers' }">
      <RowsInput v-if="ed.key === 'resolvers'" v-model="ed.list" :placeholder="S.resolversPh" :check="resolverErr" :bad="ed.tried && !!edErr" @error="(e) => (ed.listErr = e)" />
      <input
        v-else
        v-model="ed.val"
        class="inp"
        :class="{ mono: fields[ed.key].mono, bad: ed.tried && edErr }"
        :inputmode="fields[ed.key].numeric ? 'numeric' : undefined"
        :placeholder="fields[ed.key].ph"
        spellcheck="false"
        autocapitalize="off"
        @keydown.enter="saveEdit"
      />
      <div v-if="(ed.tried || ed.listErr) && edErr" class="err">{{ edErr }}</div>
      <div class="help">{{ fields[ed.key].help }}</div>
      </div>
      <template #footer>
        <button class="btn pri" :disabled="ed.saving" @click="saveEdit">{{ T.common.save }}</button>
      </template>
    </Modal>

    <Modal fixed :open="aboutOpen" :title="T.nav.about" @close="aboutOpen = false">
      <AboutLetter />
    </Modal>
  </section>
</template>

<style scoped>
.app {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px 0;
  border-bottom: 1px solid var(--divider);
}
.logo {
  width: 52px;
  height: 52px;
  border-radius: 12px;
  flex: none;
}
.app .ms {
  margin-top: 2px;
}
html.m .list {
  padding: 0 16px;
}
.list.sp {
  margin-top: 18px;
}
.li {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 52px;
  font-size: 16px;
  color: var(--text-0);
  cursor: pointer;
  text-decoration: none;
}
.li + .li {
  border-top: 1px solid var(--divider);
}
.li > span:first-child {
  flex: none;
}
.li .v {
  flex: 1;
  min-width: 0;
  text-align: right;
  font-size: 14px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.li .v.new {
  color: var(--primary);
}
.li .icon {
  color: var(--text-3);
}
/* 固定高度面板里：竖向排列占满内容区，输入框最多长到剩下的高度 */
.ed.full {
  height: 100%;
  display: flex;
  flex-direction: column;
}
.ed.full > * {
  flex: none;
}
.ed.full > .rows {
  flex: 0 1 auto;
}
.help {
  margin-top: 10px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--text-3);
}
</style>
