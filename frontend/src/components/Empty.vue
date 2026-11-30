<script setup lang="ts">
import Icon from './Icon.vue'
import type { IconName } from './icons'

defineProps<{ icon: IconName; title: string; desc?: string }>()
</script>

<template>
  <div class="empty">
    <div class="ill"><Icon :name="icon" /></div>
    <p>{{ title }}</p>
    <div v-if="desc" class="d">{{ desc }}</div>
    <div class="acts"><slot /></div>
  </div>
</template>

<style scoped>
.empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  padding: 20px;
}
.ill {
  width: 96px;
  height: 72px;
  border-radius: 12px;
  background: var(--hover);
  margin-bottom: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--text-3);
}
.ill :deep(.icon) {
  width: 40px;
  height: 40px;
}
p {
  margin: 0;
  font-size: 16px;
  line-height: 22px;
  color: var(--text-2);
}
.d {
  font-size: 13px;
  color: var(--text-3);
  max-width: 440px;
  margin: 8px 0 0;
  line-height: 1.7;
}
.acts {
  display: flex;
  gap: 10px;
  margin-top: 16px;
}
.acts:empty {
  display: none;
}
</style>
