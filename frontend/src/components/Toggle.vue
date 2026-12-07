<script setup lang="ts">
// 小号开关（28×16），和 fnOS 列表里的开关一致。
defineProps<{ disabled?: boolean; label?: string }>()
const model = defineModel<boolean>({ required: true })
</script>

<template>
  <button
    type="button"
    role="switch"
    class="sw"
    :class="{ on: model }"
    :aria-checked="model"
    :aria-label="label"
    :disabled="disabled"
    @click.stop="model = !model"
  />
</template>

<style scoped>
.sw {
  width: 28px;
  height: 16px;
  border-radius: 8px;
  background: var(--border);
  position: relative;
  display: inline-block;
  cursor: pointer;
  vertical-align: middle;
  border: 0;
  padding: 0;
  flex: none;
}
.sw::after {
  content: '';
  position: absolute;
  top: 2px;
  left: 2px;
  width: 12px;
  height: 12px;
  border-radius: 50%;
  background: #fff;
  transition: left 0.15s;
}
.sw.on {
  background: var(--primary);
}
.sw.on::after {
  left: 14px;
}
/* 手机上用大号开关（44×26），便于点按 */
html.m .sw {
  width: 44px;
  height: 26px;
  border-radius: 13px;
}
html.m .sw::after {
  top: 3px;
  left: 3px;
  width: 20px;
  height: 20px;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.2);
}
html.m .sw.on::after {
  left: 21px;
}
.sw:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}
</style>
