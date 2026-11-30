<script setup lang="ts">
import Icon from './Icon.vue'

defineProps<{ text: string }>()
</script>

<template>
  <el-tooltip :content="text" placement="top" :show-after="150" popper-class="st-tip">
    <span class="tip" tabindex="0"><Icon name="info" /></span>
  </el-tooltip>
</template>

<style scoped>
.tip {
  display: inline-flex;
  color: var(--text-3);
  cursor: help;
  vertical-align: -2px;
  margin-left: 4px;
}
.tip:hover,
.tip:focus {
  color: var(--primary);
  outline: none;
}
.tip :deep(.icon) {
  width: 14px;
  height: 14px;
}
</style>

<style>
.st-tip.el-popper {
  max-width: 320px;
  line-height: 1.6;
  font-size: 12px;
}
</style>
