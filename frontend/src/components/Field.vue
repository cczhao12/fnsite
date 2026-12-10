<script setup lang="ts">
defineProps<{ label: string; hint?: string }>()
</script>

<template>
  <label class="field">
    <span class="lbl">{{ label }}<span v-if="hint" class="muted"> · {{ hint }}</span></span>
    <slot />
  </label>
</template>
