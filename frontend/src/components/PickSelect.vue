<script setup lang="ts">
// 手机布局的选择框（参照 iOS）：点开从底部弹出选项面板，一行一项，选中的打勾；文字长时换行，选项多时在面板里滚动。
// multiple：多选，点一项切换，选好后关掉面板即可；allLabel：多选时最上面一行“全部”，什么都不选就是它。
// 桌面仍用 el-select，这个组件只在手机布局里用。
import { computed, ref } from 'vue'
import Icon from './Icon.vue'
import Modal from './Modal.vue'

export interface PickOption {
  value: string | number
  label: string // 选择框里显示的文字
  title?: string // 选项面板里的一行；不给就用 label
  sub?: string
  disabled?: boolean
}
type V = string | number

const props = defineProps<{ options: PickOption[]; title: string; placeholder?: string; disabled?: boolean; multiple?: boolean; allLabel?: string; bad?: boolean }>()
const model = defineModel<V | V[]>({ required: true })
const open = ref(false)

const picked = computed<V[]>(() => (props.multiple ? (model.value as V[]) : [model.value as V]))
const isOn = (o: PickOption) => picked.value.includes(o.value)
const shown = computed(() => {
  const labels = props.options.filter(isOn).map((o) => o.label)
  if (props.multiple && !labels.length) return props.allLabel ?? ''
  return labels.join('、')
})

function pick(o: PickOption) {
  if (o.disabled) return
  if (!props.multiple) {
    model.value = o.value
    open.value = false
    return
  }
  const cur = model.value as V[]
  model.value = cur.includes(o.value) ? cur.filter((v) => v !== o.value) : [...cur, o.value]
}
</script>

<template>
  <button type="button" class="pk" :class="{ bad, ph: !shown }" :disabled="disabled" @click="open = true">
    <span class="pv">{{ shown || placeholder }}</span>
    <Icon name="chevron" />
  </button>
  <Modal :open="open" :title="title" @close="open = false">
    <div class="opts">
      <div v-if="multiple && allLabel" class="op" :class="{ on: !picked.length }" @click="model = []">
        <div class="ot">{{ allLabel }}</div>
        <Icon v-if="!picked.length" name="check" />
      </div>
      <div v-for="o in options" :key="o.value" class="op" :class="{ on: isOn(o), dis: o.disabled }" @click="pick(o)">
        <div class="ot">
          {{ o.title ?? o.label }}
          <small v-if="o.sub">{{ o.sub }}</small>
        </div>
        <Icon v-if="isOn(o)" name="check" />
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.pk {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-width: 0;
  height: 48px;
  padding: 0 14px 0 16px;
  border: 0;
  border-radius: 12px;
  background: var(--fill);
  color: var(--text-0);
  font: inherit;
  font-size: 16px;
  text-align: left;
  cursor: pointer;
}
.pk.ph .pv {
  color: var(--text-3);
}
.pk.bad {
  box-shadow: inset 0 0 0 1px var(--danger);
}
.pk:disabled {
  opacity: 0.5;
  cursor: default;
}
.pv {
  flex: 1;
  min-width: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pk .icon {
  flex: none;
  color: var(--text-3);
}
.opts {
  border-radius: 12px;
  background: var(--fill);
  padding: 0 16px;
}
.op {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 52px;
  padding: 12px 0;
  cursor: pointer;
}
.op + .op {
  border-top: 1px solid var(--divider);
}
.ot {
  flex: 1;
  min-width: 0;
  font-size: 16px;
  line-height: 1.45;
  color: var(--text-0);
  overflow-wrap: anywhere;
}
.ot small {
  display: block;
  margin-top: 2px;
  font-size: 13px;
  color: var(--text-3);
}
.op.on .ot {
  color: var(--primary);
}
.op .icon {
  flex: none;
  color: var(--primary);
}
.op.dis {
  opacity: 0.4;
  cursor: default;
}
</style>
