<script setup lang="ts">
import { ElMessageBox } from 'element-plus'
import { computed, onMounted, ref } from 'vue'
import { api, type LogEntry } from '../api'
import Empty from '../components/Empty.vue'
import { T } from '../i18n'
import { fmtTime } from '../lib/view'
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
  <section class="page">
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
</style>
