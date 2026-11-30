<script setup lang="ts">
// 仿 fnOS 的对话框；不用 ElDialog，是为了尺寸、间距和 fnOS 一致。
import { onBeforeUnmount, ref, watch } from 'vue'
import Icon from './Icon.vue'

// fixed：固定高度，内容在内部滚动，避免勾选、切换步骤时窗口忽大忽小。
const props = withDefaults(defineProps<{ open: boolean; title: string; width?: number; small?: boolean; fixed?: boolean | number; labelWidth?: number }>(), { width: 640 })
const fixedHeight = () => (props.fixed === true ? 620 : props.fixed || 0)
const emit = defineEmits<{ close: [] }>()

const maskEl = ref<HTMLElement>()
// 弹窗可能叠在一起（站点弹窗里打开申请证书），Esc 只关最上面的那个
function onKey(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  const masks = document.querySelectorAll('.st-mask')
  if (masks[masks.length - 1] === maskEl.value) emit('close')
}
watch(
  () => props.open,
  (o) => (o ? window.addEventListener('keydown', onKey) : window.removeEventListener('keydown', onKey)),
  { immediate: true },
)
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div v-if="open" ref="maskEl" class="mask st-mask" @mousedown.self="emit('close')">
        <div class="dlg" :class="{ sm: small }" :style="{ width: (small ? 480 : width) + 'px', '--fl-w': labelWidth ? labelWidth + 'px' : undefined, height: fixedHeight() ? `min(${fixedHeight()}px, calc(100% - 32px))` : undefined }" role="dialog" :aria-label="title">
          <div class="dh">
            <span>{{ title }}</span>
            <button class="x" type="button" :aria-label="title" @click="emit('close')"><Icon name="close" /></button>
          </div>
          <div class="db"><slot /></div>
          <div class="df"><slot name="footer" /></div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.mask {
  position: fixed;
  inset: 0;
  background: var(--mask);
  z-index: 2000;
}
.dlg {
  position: absolute;
  left: 50%;
  top: 16px;
  transform: translateX(-50%);
  max-width: calc(100% - 32px);
  max-height: calc(100% - 32px);
  background: var(--modal);
  border-radius: 12px;
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow);
}
.dlg.sm {
  top: 90px;
}
.dh {
  display: flex;
  align-items: center;
  padding: 16px 20px 14px 24px;
  border-bottom: 1px solid var(--divider);
  font-size: 16px;
  font-weight: 600;
  color: var(--text-0);
}
.x {
  margin-left: auto;
  border: 0;
  background: transparent;
  color: var(--text-2);
  cursor: pointer;
  padding: 4px;
  border-radius: 6px;
  display: flex;
}
.x:hover {
  background: var(--hover);
}
.db {
  flex: 1;
  overflow: auto;
  /* 始终给滚动条留位置：内容多少不同时，右边的输入框不会左右跳 */
  scrollbar-gutter: stable;
  padding: 20px 16px 6px 24px;
}
.df {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 10px;
  padding: 12px 24px;
  border-top: 1px solid var(--divider);
  background: var(--modal-foot);
  border-radius: 0 0 12px 12px;
}
.df:empty {
  display: none;
}
.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.15s;
}
.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}
</style>
