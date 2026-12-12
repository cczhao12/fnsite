<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import { lockPageScroll, syncViewport, unlockPageScroll } from '../viewport'

defineProps<{ title: string; wide?: boolean }>()
const emit = defineEmits<{ (e: 'close'): void }>()

// 弹窗打开期间锁住背后的页面，关闭时还原滚动位置
onMounted(() => {
  syncViewport()
  lockPageScroll()
})
onUnmounted(unlockPageScroll)
</script>

<template>
  <div class="modal-mask" @click.self="emit('close')">
    <div class="modal" :style="wide ? 'max-width:820px' : ''">
      <div class="card-head">
        <h2 class="grow">{{ title }}</h2>
        <button class="ghost" @click="emit('close')">✕</button>
      </div>
      <slot />
    </div>
  </div>
</template>
