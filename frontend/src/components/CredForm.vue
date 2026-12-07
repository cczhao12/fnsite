<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { api, type Credential, type CredentialInput } from '../api'
import { T } from '../i18n'
import { data, errText } from '../store'
import FormRow from './FormRow.vue'
import PickSelect from './PickSelect.vue'
import { mobile } from '../lib/mobile'
import Icon from './Icon.vue'
import Status from './Status.vue'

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
    // 打开另一份凭据时服务商也会变，那时 reset 已经填好它自己的值和测试结果，不能清掉
    if (props.cred?.provider === f.provider) return
    testResult.value = null
    f.values = {}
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

const msg = computed(() => (!testing.value && testResult.value && !testResult.value.ok ? testResult.value.message : ''))

defineExpose({ validate })
</script>

<template>
  <div class="cred">
    <FormRow :label="D.provider">
      <div class="row2">
        <PickSelect v-if="mobile" v-model="f.provider" :options="data.providers.map((p) => ({ value: p.id, label: p.name }))" :title="D.provider" />
        <el-select v-else v-model="f.provider" class="prov">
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
    <!-- 状态一行：左边是测试结果，右边是“测试连接”；未通过时报错原文在下面，长了就换行 -->
    <FormRow :label="D.status" :top="!!msg">
      <div class="test">
        <Status v-if="testing" dot="pending" :text="T.creds.testing" />
        <Status v-else-if="testResult" :dot="testResult.ok ? 'ok' : 'error'" :text="testResult.ok ? T.creds.testOk : T.creds.testFail" />
        <Status v-else dot="off" :text="T.creds.never" />
        <button class="btn sm tbtn" :disabled="testing" @click="test">{{ D.test }}</button>
      </div>
      <div v-if="msg" class="msg">{{ msg }}</div>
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
.tbtn {
  margin-left: auto;
  flex: none;
}
/* 报错原文：说明文字的样式，长了就换行（报错里常有不带空格的长串） */
.msg {
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--text-3);
  overflow-wrap: anywhere;
}
html.m .test {
  font-size: 15px;
}
html.m .msg {
  font-size: 13px;
}
html.m .eye {
  right: 6px;
  width: 40px;
  height: 40px;
  align-items: center;
  justify-content: center;
}
html.m .eye .icon {
  width: 20px;
  height: 20px;
}
html.m .pw .inp {
  padding-right: 48px;
}
</style>
