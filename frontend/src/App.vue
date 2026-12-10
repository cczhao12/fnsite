<script setup lang="ts">
import { onMounted, provide, ref } from 'vue'
import Overview from './views/Overview.vue'
import Sites from './views/Sites.vue'
import Certs from './views/Certs.vue'
import Logs from './views/Logs.vue'
import Settings from './views/Settings.vue'
import { api } from './api'

const tab = ref('overview')
const tick = ref(0)
const version = ref('')
const toast = ref<{ msg: string; err: boolean } | null>(null)

const tabs = [
  { k: 'overview', t: '概览' },
  { k: 'sites', t: '站点' },
  { k: 'certs', t: '证书' },
  { k: 'logs', t: '日志' },
  { k: 'settings', t: '设置' },
]

let toastTimer: number | undefined
provide('toast', (msg: string, err = false) => {
  toast.value = { msg, err }
  window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => (toast.value = null), err ? 6000 : 2600)
})

provide('refresh', () => (tick.value += 1))

onMounted(async () => {
  try {
    const p = await api.ping()
    version.value = p.version
  } catch {
    /* 首页的错误由 Overview 自己展示 */
  }
})
</script>

<template>
  <div class="app">
    <div class="topbar">
      <span class="title">HTTPS 网关</span>
      <span class="spacer" />
      <span class="small muted mono">{{ version }}</span>
      <button class="ghost" @click="tick += 1">刷新</button>
    </div>

    <div class="tabs">
      <button v-for="t in tabs" :key="t.k" class="tab" :class="{ on: tab === t.k }" @click="tab = t.k">
        {{ t.t }}
      </button>
    </div>

    <Overview v-if="tab === 'overview'" :key="'o' + tick" />
    <Sites v-else-if="tab === 'sites'" :key="'s' + tick" />
    <Certs v-else-if="tab === 'certs'" :key="'c' + tick" />
    <Logs v-else-if="tab === 'logs'" :key="'l' + tick" />
    <Settings v-else :key="'g' + tick" />

    <div class="bottom-nav">
      <button v-for="t in tabs" :key="t.k" :class="{ on: tab === t.k }" @click="tab = t.k">{{ t.t }}</button>
    </div>

    <div v-if="toast" class="toast" :class="{ err: toast.err }">{{ toast.msg }}</div>
  </div>
</template>
