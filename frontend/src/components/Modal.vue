<script setup lang="ts">
defineProps<{ title: string; wide?: boolean }>()
const emit = defineEmits<{ (e: 'close'): void }>()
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
