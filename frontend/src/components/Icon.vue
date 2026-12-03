<script setup lang="ts">
// 自己画的简单线条图标（16×16），不使用 fnOS 的图标文件。
import type { IconName } from './icons'

defineProps<{ name: IconName }>()
</script>

<template>
  <svg class="icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <template v-if="name === 'home'">
      <rect x="2" y="2" width="5" height="5" rx="1" /><rect x="9" y="2" width="5" height="5" rx="1" /><rect x="2" y="9" width="5" height="5" rx="1" /><rect x="9" y="9" width="5" height="5" rx="1" />
    </template>
    <template v-else-if="name === 'site'">
      <circle cx="8" cy="8" r="6.2" /><path d="M1.8 8h12.4M8 1.8c1.8 1.9 2.6 4 2.6 6.2S9.8 12.3 8 14.2C6.2 12.3 5.4 10.2 5.4 8S6.2 3.7 8 1.8z" />
    </template>
    <template v-else-if="name === 'cert'">
      <rect x="3" y="7" width="10" height="7" rx="1.5" /><path d="M5.5 7V5a2.5 2.5 0 015 0v2" />
    </template>
    <template v-else-if="name === 'settings'">
      <circle cx="8" cy="8" r="2.2" /><path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4" />
    </template>
    <template v-else-if="name === 'log'">
      <rect x="2.5" y="2" width="11" height="12" rx="1.5" /><path d="M5 5.5h6M5 8h6M5 10.5h4" />
    </template>
    <template v-else-if="name === 'info'">
      <circle cx="8" cy="8" r="6.2" /><path d="M8 7v4.2M8 4.8v.2" />
    </template>
    <template v-else-if="name === 'proxy'">
      <path d="M2 5h10M9 2l3 3-3 3M14 11H4M7 8l-3 3 3 3" />
    </template>
    <template v-else-if="name === 'folder'">
      <path d="M2 4.5A1.5 1.5 0 013.5 3h3l1.5 1.5h4.5A1.5 1.5 0 0114 6v5.5a1.5 1.5 0 01-1.5 1.5h-9A1.5 1.5 0 012 11.5z" />
    </template>
    <template v-else-if="name === 'plus'"><path d="M8 3v10M3 8h10" /></template>
    <template v-else-if="name === 'open'"><path d="M6 3H3.5A1.5 1.5 0 002 4.5v8A1.5 1.5 0 003.5 14h8a1.5 1.5 0 001.5-1.5V10M9 2h5v5M14 2L7.5 8.5" /></template>
    <template v-else-if="name === 'close'"><path d="M4 4l8 8M12 4l-8 8" /></template>
    <template v-else-if="name === 'check'"><path d="M3 8.5l3 3 7-7" /></template>
    <template v-else-if="name === 'code'"><path d="M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5M9 3l-2 10" /></template>
    <template v-else-if="name === 'help'"><circle cx="8" cy="8" r="6.2" /><path d="M6.2 6.2a1.9 1.9 0 013.6.8c0 1.3-1.8 1.6-1.8 2.8M8 11.6v.2" /></template>
    <template v-else-if="name === 'bug'"><rect x="4.5" y="5" width="7" height="8.5" rx="3.5" /><path d="M6 5a2 2 0 014 0M8 8v5.5M2 9h2.5M11.5 9H14M2.5 5.5l2 1.5M13.5 5.5l-2 1.5M2.5 13l2-1.5M13.5 13l-2-1.5" /></template>
    <template v-else-if="name === 'star'"><path d="M8 2.2l1.75 3.6 3.95.55-2.87 2.78.69 3.94L8 11.2l-3.52 1.87.69-3.94L2.3 6.35l3.95-.55z" /></template>
    <template v-else-if="name === 'notes'"><path d="M4 2.5h6l2.5 2.5v8.5H4z" /><path d="M10 2.5V5h2.5M6 8h4.5M6 10.5h4.5" /></template>
    <template v-else-if="name === 'license'"><path d="M8 1.8l5 2v4c0 3-2.2 5.2-5 6.4-2.8-1.2-5-3.4-5-6.4v-4z" /><path d="M5.8 8l1.6 1.6 2.9-3" /></template>
    <template v-else-if="name === 'eye'"><path d="M1.5 8S4 3.5 8 3.5 14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8z" /><circle cx="8" cy="8" r="2" /></template>
    <template v-else-if="name === 'eyeOff'"><path d="M6.6 3.7A6.5 6.5 0 018 3.5c4 0 6.5 4.5 6.5 4.5a11 11 0 01-1.7 2.2M4.2 4.9C2.5 6.1 1.5 8 1.5 8S4 12.5 8 12.5a6.2 6.2 0 003.3-.9M6.6 6.6a2 2 0 002.8 2.8M2 2l12 12" /></template>
    <template v-else-if="name === 'chevron'"><path d="M4.5 6.5L8 10l3.5-3.5" /></template>
    <template v-else-if="name === 'external'"><path d="M9 2.5h4.5V7M13.5 2.5L8 8M6.5 3.5h-3v9h9v-3" /></template>
  </svg>
</template>

<style scoped>
.icon {
  width: 16px;
  height: 16px;
  flex: none;
}
</style>
