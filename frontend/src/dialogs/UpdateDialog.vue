<script setup lang="ts">
// 合并显示当前版本之后每个版本的更新日志（新的在前）；固定高度，日志多了在内容区里滚动。
import { computed } from 'vue'
import Modal from '../components/Modal.vue'
import { T } from '../i18n'
import { noteLines, update } from '../lib/update'

const A = T.about
const pending = computed(() => (update.check.s === 'new' ? update.check.pending : []))
const latest = computed(() => pending.value[0])

function day(iso: string) {
  const d = new Date(iso)
  return isNaN(d.getTime()) ? '' : d.toLocaleDateString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' })
}

function download() {
  const r = latest.value
  if (r) window.open(r.download || r.page, '_blank', 'noopener')
}
</script>

<template>
  <Modal :open="update.dialog && !!latest" :title="latest ? A.newVersion(latest.version) : ''" :width="560" :fixed="480" @close="update.dialog = false">
    <section v-for="r in pending" :key="r.version" class="ver">
      <h4>
        <span class="mono">v{{ r.version }}</span><em>{{ day(r.date) }}</em>
      </h4>
      <template v-if="noteLines(r.notes).length">
        <template v-for="(l, i) in noteLines(r.notes)" :key="i">
          <div v-if="l.kind === 'h'" class="h">{{ l.text }}</div>
          <div v-else-if="l.kind === 'li'" class="li">{{ l.text }}</div>
          <div v-else class="p">{{ l.text }}</div>
        </template>
      </template>
      <div v-else class="p mute">{{ A.noNotes }}</div>
    </section>
    <template #footer>
      <span class="hint">{{ A.installHint }}</span>
      <button class="btn cancel" @click="update.dialog = false">{{ T.common.close }}</button>
      <button class="btn pri" @click="download">{{ latest?.download ? A.download : A.viewRelease }}</button>
    </template>
  </Modal>
</template>

<style scoped>
.ver + .ver {
  margin-top: 18px;
  padding-top: 16px;
  border-top: 1px solid var(--divider);
}
h4 {
  margin: 0 0 8px;
  display: flex;
  align-items: baseline;
  gap: 10px;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-0);
}
h4 em {
  font-style: normal;
  font-weight: 400;
  font-size: 12px;
  color: var(--text-3);
}
.h {
  margin: 8px 0 4px;
  font-size: 13px;
  font-weight: 600;
  color: var(--text-1);
}
.li,
.p {
  font-size: 13px;
  line-height: 1.8;
  color: var(--text-1);
}
.li {
  position: relative;
  padding-left: 14px;
}
.li::before {
  content: '';
  position: absolute;
  left: 3px;
  top: 0.8em;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--text-3);
}
.mute {
  color: var(--text-3);
}
.hint {
  margin-right: auto;
  font-size: 12px;
  color: var(--text-3);
}
</style>
