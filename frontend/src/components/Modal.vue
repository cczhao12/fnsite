<script setup lang="ts">
// 仿 fnOS 的对话框；不用 ElDialog，是为了尺寸、间距和 fnOS 一致。
// 手机布局里变成从底部弹出的面板（参照飞牛 App）：标题居中、右上角 ✕，下滑或按返回键关闭。
import { onBeforeUnmount, ref, watch } from 'vue'
import { backClosable, mobile } from '../lib/mobile'
import Icon from './Icon.vue'

// fixed：固定高度，内容在内部滚动，避免勾选、切换步骤时窗口忽大忽小（手机上是接近全屏的高度）。
// act：手机上的操作面板（底色和表单面板不同，见 theme.css）。
const props = withDefaults(defineProps<{ open: boolean; title?: string; width?: number; small?: boolean; fixed?: boolean | number; labelWidth?: number; act?: boolean }>(), { width: 640, title: '' })
const fixedHeight = () => (props.fixed === true ? 620 : props.fixed || 0)
const emit = defineEmits<{ close: [] }>()

const maskEl = ref<HTMLElement>()
// 弹窗可能叠在一起（站点弹窗里打开申请证书），Esc 只关最上面的那个
function onKey(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  const masks = document.querySelectorAll('.st-mask')
  if (masks[masks.length - 1] === maskEl.value) emit('close')
}
let release: (() => void) | undefined
watch(
  () => props.open,
  (o) => {
    if (o) {
      window.addEventListener('keydown', onKey)
      if (mobile.value) release = backClosable(() => emit('close'))
    } else {
      window.removeEventListener('keydown', onKey)
      release?.()
      release = undefined
    }
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKey)
  release?.()
})

// 下滑关闭：从标题栏往下拖，超过 1/4 面板高度或者甩得快就关掉
const drag = ref(0)
let y0 = 0
let t0 = 0
function onTouchStart(e: TouchEvent) {
  y0 = e.touches[0].clientY
  t0 = e.timeStamp
}
function onTouchMove(e: TouchEvent) {
  drag.value = Math.max(0, e.touches[0].clientY - y0)
}
function onTouchEnd(e: TouchEvent) {
  const h = (e.currentTarget as HTMLElement).parentElement?.offsetHeight ?? 400
  const fast = drag.value > 40 && drag.value / Math.max(1, e.timeStamp - t0) > 0.5
  if (drag.value > h / 4 || fast) emit('close')
  drag.value = 0
}
</script>

<template>
  <Teleport to="body">
    <Transition :name="mobile ? 'rise' : 'fade'">
      <div v-if="open && !mobile" ref="maskEl" class="mask st-mask" @mousedown.self="emit('close')">
        <div class="dlg" :class="{ sm: small }" :style="{ width: (small ? 480 : width) + 'px', '--fl-w': labelWidth ? labelWidth + 'px' : undefined, height: fixedHeight() ? `min(${fixedHeight()}px, calc(100% - 32px))` : undefined }" role="dialog" :aria-label="title">
          <div class="dh">
            <span>{{ title }}</span>
            <button class="x" type="button" :aria-label="title" @click="emit('close')"><Icon name="close" /></button>
          </div>
          <div class="db"><slot /></div>
          <div class="df"><slot name="footer" /></div>
        </div>
      </div>
      <div v-else-if="open" ref="maskEl" class="mask st-mask m-mask" @click.self="emit('close')">
        <div class="sheet" :class="{ full: fixed, act }" :style="{ transform: drag ? `translateY(${drag}px)` : undefined, transition: drag ? 'none' : undefined }" role="dialog" :aria-label="title">
          <div class="sh" :class="{ custom: !!$slots.head }" @touchstart.passive="onTouchStart" @touchmove.passive="onTouchMove" @touchend="onTouchEnd">
            <slot name="head"><span class="st">{{ title }}</span></slot>
            <button class="x" type="button" :aria-label="title" @click="emit('close')"><Icon name="close" /></button>
          </div>
          <div class="sb"><slot /></div>
          <div class="sf"><slot name="footer" /></div>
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

/* —— 手机：底部面板 —— */
.m-mask {
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
}
.sheet {
  --fl-w: auto;
  max-height: calc(100% - 48px - env(safe-area-inset-top));
  background: var(--sheet);
  border-radius: 20px 20px 0 0;
  display: flex;
  flex-direction: column;
  box-shadow: 0 -8px 30px rgba(0, 0, 0, 0.25);
  transition: transform 0.25s ease;
}
.sheet.full {
  height: calc(100% - 48px - env(safe-area-inset-top));
}
.sheet.act {
  background: var(--sheet-act);
}
.sh {
  flex: none;
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 64px;
  padding: 16px 56px 10px;
  touch-action: none;
}
.sh.custom {
  justify-content: flex-start;
  padding-left: 20px;
}
.st {
  font-size: 18px;
  font-weight: 600;
  color: var(--text-0);
  text-align: center;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.sh .x {
  position: absolute;
  right: 8px;
  top: 12px;
  width: 44px;
  height: 44px;
  align-items: center;
  justify-content: center;
  color: var(--text-1);
}
.sh .x :deep(.icon) {
  width: 20px;
  height: 20px;
}
.sb {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  -webkit-overflow-scrolling: touch;
  scrollbar-width: none;
  padding: 4px 16px 16px;
}
.sf {
  flex: none;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 16px calc(14px + env(safe-area-inset-bottom));
}
.sf:empty {
  display: none;
}
.sb:has(+ .sf:empty) {
  padding-bottom: calc(16px + env(safe-area-inset-bottom));
}
.rise-enter-active,
.rise-leave-active {
  transition: background-color 0.25s;
}
.rise-enter-active .sheet,
.rise-leave-active .sheet {
  transition: transform 0.25s ease;
}
.rise-enter-from,
.rise-leave-to {
  background-color: transparent;
}
.rise-enter-from .sheet,
.rise-leave-to .sheet {
  transform: translateY(100%);
}
</style>
