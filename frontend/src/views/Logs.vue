<script setup lang="ts">
import { inject, onMounted, onUnmounted, ref } from 'vue'
import { api } from '../api'

const toast = inject<(m: string, e?: boolean) => void>('toast')!
const mode = ref<'access' | 'events'>('access')
const access = ref<any[]>([])
const events = ref<any[]>([])
const host = ref('')
const status = ref('')
const auto = ref(true)
const err = ref('')
// 长 URI / 长详情默认折成一行，点一下展开；展开状态按行号记，自动刷新不重置
const openRows = ref<Record<string, boolean>>({})
function isOpen(key: string) { return !!openRows.value[key] }
function toggleRow(key: string) { openRows.value[key] = !openRows.value[key] }
function isLong(e: any) { return (e.method + ' ' + (e.uri || '')).length > 42 }
let timer: number | undefined

async function loadAccess() {
  try {
    const r = await api.accessLog({ limit: '200', host: host.value, status: status.value })
    access.value = r.entries || []
    err.value = ''
  } catch (e: any) {
    err.value = e.message
  }
}
async function loadEvents() {
  try {
    const r = await api.eventLog(200)
    events.value = r.events || []
    err.value = ''
  } catch (e: any) {
    err.value = e.message
  }
}
async function load() {
  if (mode.value === 'access') await loadAccess()
  else await loadEvents()
}

onMounted(() => {
  load()
  timer = window.setInterval(() => {
    if (auto.value) load()
  }, 2000)
})
onUnmounted(() => window.clearInterval(timer))

function fmt(ts: string) {
  if (!ts) return ''
  const d = new Date(ts)
  return d.toLocaleString()
}
function statusCls(s: number) {
  if (s >= 500) return 'err'
  if (s >= 400) return 'warn'
  if (s >= 300) return 'off'
  return 'ok'
}
async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast('已复制')
  } catch {
    toast('复制失败，请手动选中', true)
  }
}
</script>

<template>
  <div class="card">
    <div class="card-head">
      <h2 class="grow">日志</h2>
      <select v-model="mode" style="width: auto" @change="load">
        <option value="access">访问日志</option>
        <option value="events">事件 / 审计</option>
      </select>
      <button class="ghost" @click="load">刷新</button>
      <label class="small muted"><input v-model="auto" type="checkbox" style="width: auto" /> 自动刷新</label>
    </div>
    <p v-if="err" class="small" style="color: var(--danger)">{{ err }}</p>

    <template v-if="mode === 'access'">
      <div class="row log-filter">
        <input v-model="host" placeholder="按域名过滤" style="flex: 2" @keyup.enter="loadAccess" />
        <select v-model="status" style="flex: 1" @change="loadAccess">
          <option value="">全部状态</option>
          <option value="2xx">2xx</option>
          <option value="3xx">3xx</option>
          <option value="4xx">4xx</option>
          <option value="5xx">5xx</option>
        </select>
      </div>
      <div v-if="!access.length" class="empty">暂无访问记录（访问一次站点后再看）</div>
      <table v-else class="tbl-log">
        <thead><tr><th>时间</th><th>域名</th><th>请求</th><th>状态</th><th>耗时</th><th>大小</th><th>来源 IP</th></tr></thead>
        <tbody>
          <tr v-for="(e, i) in access" :key="i">
            <td class="num small">{{ fmt(e.ts) }}</td>
            <td class="mono small">{{ e.host }}</td>
            <td class="mono small req" :class="{ open: isOpen('a' + i) }"
                :title="isLong(e) ? '点击展开完整请求' : ''">
              <span class="req-text">{{ e.method }} {{ e.uri }}</span>
              <button v-if="isLong(e)" class="req-toggle" @click="toggleRow('a' + i)">
                {{ isOpen('a' + i) ? '收起' : '展开' }}
              </button>
            </td>
            <td><span class="badge" :class="statusCls(e.status)">{{ e.status }}</span></td>
            <td class="num">{{ Math.round(e.duration_ms) }} ms</td>
            <td class="num">{{ e.size }}</td>
            <td class="mono small">{{ e.remote_ip }}</td>
          </tr>
        </tbody>
      </table>
    </template>

    <template v-else>
      <div v-if="!events.length" class="empty">暂无事件</div>
      <table v-else class="tbl-log tbl-events">
        <thead><tr><th>时间</th><th>操作</th><th>对象</th><th>结果</th><th>详情</th></tr></thead>
        <tbody>
          <tr v-for="(e, i) in events" :key="i">
            <td class="num small">{{ fmt(e.ts) }}</td>
            <td class="mono small">{{ e.action }}</td>
            <td class="mono small">{{ e.target || '—' }}</td>
            <td><span class="badge" :class="e.result === 'ok' ? 'ok' : e.result === 'error' ? 'err' : 'warn'">{{ e.result || '—' }}</span></td>
            <td class="small req" :class="{ open: isOpen('e' + i) }"
                :title="(e.detail || '').length > 60 ? '点击展开完整详情' : ''">
              <span class="req-text">{{ e.detail }}</span>
              <button v-if="(e.detail || '').length > 60" class="req-toggle" @click="toggleRow('e' + i)">
                {{ isOpen('e' + i) ? '收起' : '展开' }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </template>
  </div>
</template>
