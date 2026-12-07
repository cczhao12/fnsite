<script setup lang="ts">
// 一行一项的列表输入（DNS 检查服务器）：已有的每项一行，右边删除；最后一行输入新的一项，回车或失焦时加入。
// 粘贴多项时按空白和逗号拆开。不合法的一项不加入，错误交给外层显示。
// 外层限制了高度时（手机的固定高度面板），只有已有的列表滚动，添加那一行始终在框的底部。
import { nextTick, ref } from 'vue'
import Icon from './Icon.vue'
import { T } from '../i18n'

const props = defineProps<{ placeholder?: string; bad?: boolean; check: (s: string) => string }>()
const model = defineModel<string[]>({ required: true })
const emit = defineEmits<{ error: [msg: string] }>()
const text = ref('')
const err = ref('')

function add() {
  const parts = text.value.split(/[\s,，]+/).map((s) => s.trim()).filter(Boolean)
  for (const p of parts) {
    const e = props.check(p)
    if (e) {
      err.value = e
      emit('error', e)
      text.value = p
      return
    }
    if (!model.value.includes(p)) model.value = [...model.value, p]
  }
  text.value = ''
  err.value = ''
  emit('error', '')
  // 新加的一项在列表最后，滚到能看见
  void nextTick(() => list.value?.lastElementChild?.scrollIntoView({ block: 'nearest' }))
}
const list = ref<HTMLElement>()

function remove(i: number) {
  model.value = model.value.filter((_, j) => j !== i)
}
</script>

<template>
  <div class="rows" :class="{ bad: bad || !!err }">
    <div v-if="model.length" ref="list" class="list">
      <div v-for="(v, i) in model" :key="v" class="r">
        <span class="mono v">{{ v }}</span>
        <button type="button" class="x" :aria-label="T.common.delete" @click="remove(i)"><Icon name="close" /></button>
      </div>
    </div>
    <div class="r add">
      <Icon name="plus" />
      <input v-model="text" class="mono" :placeholder="placeholder" spellcheck="false" autocapitalize="off" autocomplete="off" @keydown.enter.prevent="add" @blur="add" />
    </div>
  </div>
</template>

<style scoped>
.rows {
  display: flex;
  flex-direction: column;
  min-height: 0;
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 0 4px 0 10px;
}
.rows:focus-within {
  border-color: var(--primary);
}
.rows.bad {
  border-color: var(--danger);
}
.r {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 34px;
}
.list {
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-width: none;
}
.r + .r,
.add {
  border-top: 1px solid var(--divider);
}
.rows > .add:first-child {
  border-top: 0;
}
.add {
  flex: none;
}
.v {
  flex: 1;
  min-width: 0;
  font-size: 13px;
  color: var(--text-0);
  overflow-wrap: anywhere;
}
.x {
  flex: none;
  width: 28px;
  height: 28px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 6px;
  background: none;
  color: var(--text-3);
  cursor: pointer;
}
.x:hover {
  background: var(--hover);
  color: var(--text-1);
}
.add .icon {
  flex: none;
  color: var(--text-3);
}
.add input {
  flex: 1;
  min-width: 0;
  height: 32px;
  border: 0;
  outline: none;
  background: transparent;
  font-size: 13px;
  color: var(--text-0);
}
.add input::placeholder {
  font-family: var(--font);
  color: var(--text-3);
}

/* 手机：和面板里的其他输入框一样，填充底色、无边框，每行 48px */
html.m .rows {
  border: 0;
  border-radius: 12px;
  background: var(--fill);
  padding: 0 4px 0 16px;
}
html.m .rows:focus-within {
  box-shadow: inset 0 0 0 1px var(--primary);
}
html.m .rows.bad {
  box-shadow: inset 0 0 0 1px var(--danger);
}
html.m .r {
  min-height: 48px;
  gap: 10px;
}
html.m .v,
html.m .add input {
  font-size: 16px;
}
html.m .add input {
  height: 48px;
}
html.m .x {
  width: 44px;
  height: 44px;
}
</style>
