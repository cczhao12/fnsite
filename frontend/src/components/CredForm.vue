<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { api, type Credential, type CredentialInput } from '../api'
import { T } from '../i18n'
import { data, errText } from '../store'
import FormRow from './FormRow.vue'
import Icon from './Icon.vue'

const props = defineProps<{ cred?: Credential }>()
const D = T.credDlg

const f = reactive({ provider: '', name: '', values: {} as Record<string, string> })
const shown = reactive<Record<string, boolean>>({})
const tried = ref(false)
const testing = ref(false)
const testResult = ref<{ ok: boolean; message: string } | null>(null)

function reset() {
  tried.value = false
  const c = props.cred
  testResult.value = c?.last_test ? { ok: c.last_test.ok, message: c.last_test.message } : null
  f.provider = c?.provider ?? data.providers[0]?.id ?? ''
  f.name = c?.name ?? ''
  f.values = { ...(c?.values ?? {}) }
  for (const k of Object.keys(shown)) delete shown[k]
}
watch(() => props.cred, reset, { immediate: true })
watch(
  () => f.provider,
  () => {
    testResult.value = null
    if (!props.cred || props.cred.provider !== f.provider) f.values = {}
  },
)

const provider = computed(() => data.providers.find((p) => p.id === f.provider))

const errors = computed(() => {
  const e: Record<string, string> = {}
  if (!f.name.trim()) e.name = D.errName
  for (const fl of provider.value?.fields ?? []) {
    if (fl.required && !f.values[fl.key]?.trim()) e[fl.key] = D.errField(fl.label)
  }
  return e
})

function input(): CredentialInput {
  return {
    id: props.cred?.id, // 后端只在测的正是已保存的密钥时才记录测试结果
    name: f.name.trim(),
    provider: f.provider,
    values: Object.fromEntries(Object.entries(f.values).map(([k, v]) => [k, v.trim()])),
  }
}

/** 校验通过返回要提交的内容，否则返回 null。 */
function validate(): CredentialInput | null {
  tried.value = true
  return Object.keys(errors.value).length ? null : input()
}

async function test() {
  const fieldErrs = Object.entries(errors.value).filter(([k]) => k !== 'name')
  if (fieldErrs.length) {
    tried.value = true
    return
  }
  testing.value = true
  testResult.value = null
  try {
    testResult.value = await api.testCredential(input())
  } catch (e) {
    testResult.value = { ok: false, message: errText(e) }
  }
  testing.value = false
}

defineExpose({ validate })
</script>

<template>
  <div class="cred">
    <FormRow :label="D.provider">
      <div class="row2">
        <el-select v-model="f.provider" class="prov">
          <el-option v-for="p in data.providers" :key="p.id" :value="p.id" :label="p.name" />
        </el-select>
      </div>
    </FormRow>
    <FormRow :label="D.name" required :error="tried ? errors.name : ''">
      <input v-model="f.name" class="inp" :class="{ bad: tried && errors.name }" :placeholder="D.namePh" />
    </FormRow>
    <FormRow v-for="fl in provider?.fields ?? []" :key="fl.key" :label="fl.label" :required="fl.required" :error="tried ? errors[fl.key] : ''">
      <div v-if="fl.secret" class="pw">
        <input
          v-model="f.values[fl.key]"
          class="inp mono"
          :class="{ bad: tried && errors[fl.key] }"
          :type="shown[fl.key] ? 'text' : 'password'"
          autocomplete="new-password"
          spellcheck="false"
        />
        <button type="button" class="eye" :title="shown[fl.key] ? D.hide : D.show" @click="shown[fl.key] = !shown[fl.key]">
          <Icon :name="shown[fl.key] ? 'eyeOff' : 'eye'" />
        </button>
      </div>
      <input v-else v-model="f.values[fl.key]" class="inp mono" :class="{ bad: tried && errors[fl.key] }" autocomplete="off" spellcheck="false" />
    </FormRow>
    <FormRow :label="D.status">
      <div class="test">
        <span v-if="testing" class="muted">{{ T.creds.testing }}</span>
        <span v-else-if="testResult" :class="testResult.ok ? 'ok' : 'bad'">{{ testResult.ok ? D.testOk : D.testFail + testResult.message }}</span>
        <span v-else class="muted">{{ T.creds.never }}</span>
        <button class="btn sm" :disabled="testing" @click="test">{{ D.test }}</button>
      </div>
    </FormRow>
  </div>
</template>

<style scoped>
/* 凭据字段名较长（AccessKey Secret），标签列单独设宽 */
.cred {
  --fl-w: 124px;
}
.prov {
  flex: 1;
}
.pw {
  position: relative;
}
.pw .inp {
  padding-right: 36px;
}
.eye {
  position: absolute;
  right: 4px;
  top: 50%;
  transform: translateY(-50%);
  border: 0;
  background: transparent;
  color: var(--text-3);
  cursor: pointer;
  padding: 4px;
  border-radius: 4px;
  display: flex;
}
.eye:hover {
  color: var(--text-1);
  background: var(--hover);
}
.test {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 13px;
  min-height: 36px;
}
.test .btn {
  margin-left: auto;
  flex: none;
}
.ok {
  color: var(--success);
}
.bad {
  color: var(--danger);
}
.muted {
  color: var(--text-3);
}
</style>
