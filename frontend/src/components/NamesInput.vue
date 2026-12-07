<script setup lang="ts">
// 名字列表输入：回车、逗号、空格或失焦时把输入框里的内容加成一个名字。
import { ref } from 'vue'
import { certNameError } from '../lib/validate'

defineProps<{ placeholder?: string; bad?: boolean }>()
const model = defineModel<string[]>({ required: true })
// 输入不合法时的错误交给外层（FormRow）显示，不在这里占位置
const emit = defineEmits<{ error: [msg: string] }>()
const text = ref('')
const err = ref('')

function commit() {
  const parts = text.value.split(/[\s,，]+/).map((s) => s.trim().toLowerCase()).filter(Boolean)
  for (const p of parts) {
    const e = certNameError(p)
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
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' || e.key === ',' || e.key === ' ') {
    e.preventDefault()
    commit()
  } else if (e.key === 'Backspace' && !text.value && model.value.length) {
    model.value = model.value.slice(0, -1)
  }
}

function remove(n: string) {
  model.value = model.value.filter((x) => x !== n)
}

defineExpose({ commit })
</script>

<template>
  <div class="chips" :class="{ bad: bad || !!err }" @click="($refs.inp as HTMLInputElement).focus()">
    <span v-for="n in model" :key="n" class="c">{{ n }}<i @click.stop="remove(n)">✕</i></span>
    <input ref="inp" v-model="text" :placeholder="model.length ? '' : placeholder" spellcheck="false" @keydown="onKey" @blur="commit" />
  </div>
</template>

<style scoped>
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  min-height: 36px;
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 4px 8px;
  cursor: text;
}
.chips:focus-within {
  border-color: var(--primary);
}
.chips.bad {
  border-color: var(--danger);
}
.c {
  background: var(--hover);
  border-radius: 4px;
  padding: 2px 8px;
  font-size: 13px;
  font-family: var(--mono);
  color: var(--text-0);
}
.c i {
  font-style: normal;
  color: var(--text-3);
  margin-left: 6px;
  cursor: pointer;
}
.c i:hover {
  color: var(--danger);
}
input {
  border: 0;
  background: transparent;
  outline: none;
  color: var(--text-0);
  flex: 1;
  min-width: 140px;
  font-size: 13px;
  font-family: var(--mono);
  height: 26px;
}
input::placeholder {
  color: var(--text-3);
  font-family: var(--font);
}

/* 手机：和其他输入框一样是无边框的填充色块 */
html.m .chips {
  min-height: 48px;
  border: 0;
  border-radius: 12px;
  background: var(--fill);
  padding: 8px 12px;
}
html.m .chips:focus-within {
  box-shadow: inset 0 0 0 1px var(--primary);
}
html.m .chips.bad {
  box-shadow: inset 0 0 0 1px var(--danger);
}
html.m .chips input {
  font-size: 16px;
}
html.m .c {
  background: var(--sheet); /* 输入框是 --fill，每一项用面板底色，亮暗都看得出 */
  font-size: 14px;
  padding: 4px 10px;
}
html.m .c i {
  padding: 4px;
  margin-left: 2px;
}
</style>
