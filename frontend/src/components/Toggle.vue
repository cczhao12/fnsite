<script setup lang="ts">
const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()
</script>

<template>
  <button class="switch" :class="{ on: props.modelValue }" @click="emit('update:modelValue', !props.modelValue)">
    <i />
  </button>
</template>
