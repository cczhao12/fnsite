<script setup lang="ts">
import type { Dot } from '../lib/view'

defineProps<{ dot: Dot; text?: string; sub?: string; subTone?: 'warn' | 'error' }>()
</script>

<template>
  <span class="st" :class="dot">{{ text }}</span>
  <span v-if="sub || $slots.sub" class="st-sub" :class="subTone">{{ sub }}<slot name="sub" /></span>
</template>

<style scoped>
.st {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
  color: var(--text-1);
}
.st::before {
  content: '';
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--success);
  flex: none;
}
.st.warn::before {
  background: var(--warning);
}
.st.error::before {
  background: var(--danger);
}
.st.off::before {
  background: var(--text-3);
}
.st.pending::before {
  background: var(--primary);
}
.st-sub {
  display: block;
  font-size: 12px;
  color: var(--text-3);
  margin-top: 4px;
  white-space: nowrap;
}
.st-sub.warn {
  color: var(--warning);
}
.st-sub.error {
  color: var(--danger);
}
</style>
