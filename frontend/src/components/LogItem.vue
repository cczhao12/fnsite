<script setup lang="ts">
// 手机布局的一条日志：左边时刻，右边内容；只有警告、错误、导出带颜色标记，普通信息不标。
import { computed } from 'vue'
import type { LogEntry } from '../api'
import { T } from '../i18n'

const props = defineProps<{ entry: LogEntry; time: string; clamp?: boolean }>()
const tag = computed(() => {
  const l = props.entry
  if (l.category === 'export') return { text: T.logCategory.export, tone: 'warn' }
  if (l.level === 'error') return { text: T.logLevel.error, tone: 'error' }
  if (l.level === 'warn') return { text: T.logLevel.warn, tone: 'warn' }
  return undefined
})
</script>

<template>
  <div class="lg">
    <span class="lt mono">{{ time }}</span>
    <div class="lm" :class="{ clamp }"><span v-if="tag" class="lk" :class="tag.tone">{{ tag.text }}</span>{{ entry.message }}</div>
  </div>
</template>

<style scoped>
.lg {
  display: flex;
  gap: 12px;
  padding: 12px 0;
}
.lg + .lg {
  border-top: 1px solid var(--divider);
}
.lt {
  flex: none;
  min-width: 44px;
  font-size: 13px;
  line-height: 22px;
  color: var(--text-3);
}
.lm {
  flex: 1;
  min-width: 0;
  font-size: 15px;
  line-height: 22px;
  color: var(--text-1);
  overflow-wrap: anywhere;
}
.lm.clamp {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.lk {
  display: inline-block;
  margin-right: 6px;
  padding: 0 6px;
  border-radius: 4px;
  font-size: 12px;
  line-height: 20px;
  vertical-align: 1px;
}
.lk.warn {
  color: var(--warning);
  background: var(--warning-bg);
}
.lk.error {
  color: var(--danger);
  background: var(--danger-bg);
}
</style>
