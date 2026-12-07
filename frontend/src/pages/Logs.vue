<script setup lang="ts">
import { ElMessageBox } from 'element-plus'
import { computed, onMounted, ref } from 'vue'
import { api, type LogEntry } from '../api'
import Empty from '../components/Empty.vue'
import LogItem from '../components/LogItem.vue'
import { T } from '../i18n'
import { mobile } from '../lib/mobile'
import { fmtDay, fmtHM, fmtTime } from '../lib/view'
import { data, refresh, run } from '../store'

type Tab = 'all' | 'error' | 'cert' | 'config' | 'export'
const tab = ref<Tab>('all')
const tabs: { id: Tab; label: string }[] = [
  { id: 'all', label: T.logs.tabAll },
  { id: 'error', label: T.logs.tabError },
  { id: 'cert', label: T.logs.tabCert },
  { id: 'config', label: T.logs.tabConfig },
  { id: 'export', label: T.logs.tabExport },
]

onMounted(() => refresh().catch(() => {}))

const rows = computed(() =>
  data.logs.filter((l: LogEntry) => (tab.value === 'all' ? true : tab.value === 'error' ? l.level === 'error' : l.category === tab.value)),
)

// 手机按天分组：日志已按时间倒序
const days = computed(() => {
  const out: { day: string; items: LogEntry[] }[] = []
  for (const l of rows.value) {
    const day = fmtDay(l.time)
    if (out.at(-1)?.day !== day) out.push({ day, items: [] })
    out.at(-1)!.items.push(l)
  }
  return out
})

async function clearLogs() {
  try {
    await ElMessageBox.confirm(T.logs.clearConfirm(data.logs.length), T.logs.clearTitle, {
      confirmButtonText: T.logs.clear,
      cancelButtonText: T.common.cancel,
      confirmButtonClass: 'el-button--danger',
      type: 'warning',
    })
  } catch {
    return
  }
  if (await run(() => api.clearLogs(), T.logs.cleared)) await refresh()
}

function levelText(l: LogEntry) {
  return l.category === 'export' ? T.logCategory.export : T.logLevel[l.level]
}
function levelClass(l: LogEntry) {
  return l.category === 'export' ? 'w' : { info: 'i', warn: 'w', error: 'e' }[l.level]
}
</script>

<template>
  <section v-if="mobile" class="page">
    <div class="mtabs">
      <span v-for="t in tabs" :key="t.id" :class="{ on: tab === t.id }" @click="tab = t.id">{{ t.label }}</span>
    </div>
    <div class="mbar">
      <span>{{ T.logs.recent(data.logs.length) }}</span>
      <button class="btn sm soft" :disabled="!data.logs.length" @click="clearLogs">{{ T.logs.clear }}</button>
    </div>
    <template v-if="rows.length">
      <template v-for="g in days" :key="g.day">
        <div class="mgt">{{ g.day }}</div>
        <div class="mc mlist">
          <LogItem v-for="(l, i) in g.items" :key="i" :entry="l" :time="fmtHM(l.time)" />
        </div>
      </template>
    </template>
    <Empty v-else icon="log" :title="T.logs.empty" />
  </section>
  <section v-else class="page">
    <div class="bar">
      <div class="pills">
        <span v-for="t in tabs" :key="t.id" :class="{ on: tab === t.id }" @click="tab = t.id">{{ t.label }}</span>
      </div>
      <div class="r">
        <span class="note">{{ T.logs.recent(data.logs.length) }}</span>
        <button class="btn sm" :disabled="!data.logs.length" @click="clearLogs">{{ T.logs.clear }}</button>
      </div>
    </div>
    <div v-if="rows.length" class="scroll">
      <table class="tbl logs">
        <tbody>
          <tr v-for="(l, i) in rows" :key="i">
            <td class="mono t">{{ fmtTime(l.time) }}</td>
            <td class="lvc"><span class="lv" :class="levelClass(l)">{{ levelText(l) }}</span></td>
            <td class="msg">{{ l.message }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <Empty v-else icon="log" :title="T.logs.empty" />
  </section>
</template>

<style scoped>
.logs td {
  height: 48px;
}
.t {
  width: 120px;
  white-space: nowrap;
  color: var(--text-3);
}
.lvc {
  width: 56px;
}
.lv {
  font-size: 12px;
  font-weight: 600;
}
.lv.e {
  color: var(--danger);
}
.lv.w {
  color: var(--warning);
}
.lv.i {
  color: var(--text-3);
}
.msg {
  color: var(--text-1);
  word-break: break-all;
}

/* —— 手机 —— */
.mbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 0 4px 10px;
  font-size: 13px;
  color: var(--text-3);
}
html.m .mc.mlist {
  padding: 0 16px;
}
</style>
