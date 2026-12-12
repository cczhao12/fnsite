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

// ---- 列宽：可拖，记住在浏览器里 ----
// 0 表示「吃剩下的宽度」：访问日志是请求列，事件日志是详情列。
type LogKey = 'access' | 'events'
const DEF: Record<LogKey, number[]> = {
  access: [172, 182, 0, 96, 104, 80, 168],
  events: [172, 210, 210, 80, 0],
}
const customCols = ref(false)
const cols = ref<Record<LogKey, number[]>>(loadCols())
const wrapEl = ref<HTMLElement | null>(null)

function loadCols() {
  try {
    const raw = localStorage.getItem('fnsite.logs.cols')
    if (raw) {
      const o = JSON.parse(raw)
      if (Array.isArray(o?.access) && o.access.length === DEF.access.length &&
          Array.isArray(o?.events) && o.events.length === DEF.events.length) {
        customCols.value = true
        return o as Record<LogKey, number[]>
      }
    }
  } catch {}
  return JSON.parse(JSON.stringify(DEF)) as Record<LogKey, number[]>
}
function saveCols() {
  try {
    localStorage.setItem('fnsite.logs.cols', JSON.stringify(cols.value))
    customCols.value = true
  } catch {}
}
function resetCols() {
  cols.value = JSON.parse(JSON.stringify(DEF))
  try { localStorage.removeItem('fnsite.logs.cols') } catch {}
  customCols.value = false
}

// 单列宽度上下限：拖宽了就让表格横向滚动，不再把别的列压扁
function clampWidth(_key: LogKey, _idx: number, want: number) {
  return Math.max(56, Math.min(want, 900))
}

let drag: { key: LogKey; idx: number; x: number; w: number } | null = null
function startDrag(ev: PointerEvent, key: LogKey, idx: number) {
  drag = { key, idx, x: ev.clientX, w: cols.value[key][idx] }
  document.body.classList.add('col-dragging')
  window.addEventListener('pointermove', onDrag)
  window.addEventListener('pointerup', endDrag)
  window.addEventListener('pointercancel', endDrag)
}
function onDrag(ev: PointerEvent) {
  if (!drag) return
  cols.value[drag.key][drag.idx] = clampWidth(drag.key, drag.idx, Math.round(drag.w + ev.clientX - drag.x))
}
function endDrag() {
  if (!drag) return
  drag = null
  document.body.classList.remove('col-dragging')
  window.removeEventListener('pointermove', onDrag)
  window.removeEventListener('pointerup', endDrag)
  window.removeEventListener('pointercancel', endDrag)
  saveCols()
}

// 窗口比列宽总和还窄时，表格按这个最小宽度渲染，由外层横向滚动——
// 压在 120px 里挤成一列一个字，比滚动难看得多
function minWidth(key: LogKey) {
  return cols.value[key].reduce((s, w) => s + w, 0) + 220
}

// ---- 清空日志：点一下变「确认清空」，4 秒内不点自动还原 ----
const confirming = ref(false)
let confirmTimer: number | undefined
function askClear() {
  if (!confirming.value) {
    confirming.value = true
    window.clearTimeout(confirmTimer)
    confirmTimer = window.setTimeout(() => { confirming.value = false }, 4000)
    return
  }
  clearConfirmTimer()
  doClear()
}
function clearConfirmTimer() {
  confirming.value = false
  window.clearTimeout(confirmTimer)
}
async function doClear() {
  const kind = mode.value === 'access' ? 'access' : 'events'
  try {
    const r = await api.clearLogs(kind)
    toast(kind === 'access' ? `已清空访问日志（${r.files} 个文件）` : '已清空事件日志')
    if (kind === 'access') access.value = []
    else events.value = []
    await load()
  } catch (e: any) {
    toast(e.message || '清空失败', true)
  }
}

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
onUnmounted(() => {
  window.clearInterval(timer)
  window.clearTimeout(confirmTimer)
  document.body.classList.remove('col-dragging')
})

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

// status=101 是 WebSocket 升级成功：Caddy 在**连接断开**时落一条日志，
// duration 记的是连接存活时长（可以几十分钟），照「耗时 XXX ms」显示会被当成处理慢。
function isWS(e: any) { return e?.status === 101 }
function fmtLifetime(sec: number) {
  const s = Math.max(0, Math.round(sec || 0))
  if (s < 60) return s + 's'
  const m = Math.floor(s / 60)
  const rs = s % 60
  if (m < 60) return rs ? `${m}m${rs}s` : `${m}m`
  const h = Math.floor(m / 60)
  const rm = m % 60
  return rm ? `${h}h${rm}m` : `${h}h`
}
function fmtDuration(e: any) {
  if (isWS(e)) return fmtLifetime((e.duration_ms || 0) / 1000)
  return Math.round(e.duration_ms || 0) + ' ms'
}
function durTitle(e: any) {
  return isWS(e)
    ? 'WebSocket 长连接：这里显示连接建立到断开的存活时长；时间列是断开时刻，建立时刻 ≈ 时间 − 时长'
    : ''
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
      <button class="ghost" :class="{ danger: confirming }" @click="askClear">
        {{ confirming ? '确认清空' : '清空' }}
      </button>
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
          <option value="101">101 · WebSocket</option>
        </select>
      </div>
      <p class="hint-line">
        拖表头右边缘可以调列宽，双击分隔线恢复默认
        <a v-if="customCols" href="#" @click.prevent="resetCols">恢复默认列宽</a>
      </p>
      <div v-if="!access.length" class="empty">暂无访问记录（访问一次站点后再看）</div>
      <div v-else ref="wrapEl" class="tbl-wrap">
        <table class="tbl-log" :style="{ minWidth: minWidth('access') + 'px' }">
          <colgroup>
            <col v-for="(w, ci) in cols.access" :key="ci" :style="w ? { width: w + 'px' } : {}" />
          </colgroup>
          <thead>
            <tr>
              <th v-for="(t, hi) in ['时间', '域名', '请求', '状态', '耗时', '大小', '来源 IP']" :key="t">
                {{ t }}
                <span v-if="hi < 6" class="col-grip" title="拖动调整列宽"
                      @pointerdown.prevent="startDrag($event, 'access', hi)" @dblclick="resetCols" />
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(e, i) in access" :key="i">
              <td class="num small">{{ fmt(e.ts) }}</td>
              <td class="mono small ell" :title="e.host">{{ e.host }}</td>
              <td class="mono small req" :class="{ open: isOpen('a' + i) }"
                  :title="isLong(e) ? '点击展开完整请求' : ''">
                <div class="req-row">
                  <span class="req-text">{{ e.method }} {{ e.uri }}</span>
                  <button v-if="isLong(e)" class="req-toggle" @click="toggleRow('a' + i)">
                    {{ isOpen('a' + i) ? '收起' : '展开' }}
                  </button>
                </div>
              </td>
              <td>
                <span v-if="isWS(e)" class="badge ok" title="101 Switching Protocols">WebSocket</span>
                <span v-else class="badge" :class="statusCls(e.status)">{{ e.status }}</span>
              </td>
              <td class="num lifetime" :title="durTitle(e)">
                {{ fmtDuration(e) }}<span v-if="isWS(e)" class="lifetime-tag">连接</span>
              </td>
              <td class="num">{{ e.size }}</td>
              <td class="mono small ell" :title="e.remote_ip">{{ e.remote_ip }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else>
      <p class="hint-line">
        拖表头右边缘可以调列宽；「操作」「对象」过长时省略，悬停看全称
        <a v-if="customCols" href="#" @click.prevent="resetCols">恢复默认列宽</a>
      </p>
      <div v-if="!events.length" class="empty">暂无事件</div>
      <div v-else ref="wrapEl" class="tbl-wrap">
        <table class="tbl-log tbl-events" :style="{ minWidth: minWidth('events') + 'px' }">
          <colgroup>
            <col v-for="(w, ci) in cols.events" :key="ci" :style="w ? { width: w + 'px' } : {}" />
          </colgroup>
          <thead>
            <tr>
              <th v-for="(t, hi) in ['时间', '操作', '对象', '结果', '详情']" :key="t">
                {{ t }}
                <span v-if="hi < 4" class="col-grip" title="拖动调整列宽"
                      @pointerdown.prevent="startDrag($event, 'events', hi)" @dblclick="resetCols" />
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(e, i) in events" :key="i">
              <td class="num small">{{ fmt(e.ts) }}</td>
              <td class="mono small ell" :title="e.action + (e.actor ? ' · ' + e.actor : '')">
                {{ e.action }}<span class="actor">{{ e.actor ? ' · ' + e.actor : '' }}</span>
              </td>
              <td class="mono small ell" :title="e.target || ''">{{ e.target || '—' }}</td>
              <td><span class="badge" :class="e.result === 'ok' ? 'ok' : e.result === 'error' ? 'err' : 'warn'">{{ e.result || '—' }}</span></td>
              <td class="small req" :class="{ open: isOpen('e' + i) }"
                  :title="(e.detail || '').length > 60 ? '点击展开完整详情' : ''">
                <div class="req-row">
                  <span class="req-text">{{ e.detail }}</span>
                  <button v-if="(e.detail || '').length > 60" class="req-toggle" @click="toggleRow('e' + i)">
                    {{ isOpen('e' + i) ? '收起' : '展开' }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>
