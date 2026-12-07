<script setup lang="ts">
// 手机布局的操作面板（参照飞牛 App）：上面是对象的名称和状态，下面是一排大按钮和几行次要操作。
import Icon from './Icon.vue'
import type { IconName } from './icons'
import Modal from './Modal.vue'

export interface Act {
  label: string
  icon: IconName
  act: () => void
  disabled?: boolean
  danger?: boolean
}

defineProps<{ open: boolean; icon?: IconName; title: string; sub?: string; tiles?: Act[]; rows?: Act[] }>()
const emit = defineEmits<{ close: [] }>()

function pick(a: Act) {
  if (a.disabled) return
  emit('close')
  a.act()
}
</script>

<template>
  <Modal :open="open" :title="title" act @close="emit('close')">
    <template #head>
      <div class="ahd">
        <span v-if="icon" class="mic"><Icon :name="icon" /></span>
        <div class="mmid">
          <div class="mh">{{ title }}</div>
          <div v-if="sub || $slots.sub" class="ms"><slot name="sub">{{ sub }}</slot></div>
        </div>
      </div>
    </template>
    <div v-if="tiles?.length" class="tiles">
      <button v-for="a in tiles" :key="a.label" type="button" class="tile" :class="{ dng: a.danger }" :disabled="a.disabled" @click="pick(a)">
        <Icon :name="a.icon" />{{ a.label }}
      </button>
    </div>
    <div v-if="rows?.length" class="rows">
      <button v-for="a in rows" :key="a.label" type="button" class="row" :class="{ dng: a.danger }" :disabled="a.disabled" @click="pick(a)">
        <span>{{ a.label }}</span><Icon :name="a.icon" />
      </button>
    </div>
    <slot />
  </Modal>
</template>

<style scoped>
.ahd {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  flex: 1;
  text-align: left;
}
.tiles {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
  margin-bottom: 10px;
}
.tile,
.row {
  border: 0;
  font: inherit;
  color: var(--text-0);
  background: var(--tile);
  cursor: pointer;
}
.tile {
  height: 84px;
  border-radius: 14px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  font-size: 14px;
}
.tile .icon,
.row .icon {
  width: 24px;
  height: 24px;
}
.rows {
  background: var(--tile);
  border-radius: 14px;
  padding: 0 16px;
  margin-bottom: 10px;
}
.row {
  width: 100%;
  display: flex;
  justify-content: space-between;
  align-items: center;
  height: 54px;
  padding: 0;
  font-size: 16px;
  font-weight: 600;
}
.row + .row {
  border-top: 1px solid var(--divider);
}
.dng {
  color: var(--danger);
}
button:disabled {
  opacity: 0.35;
  cursor: default;
}
</style>
