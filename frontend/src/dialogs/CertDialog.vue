<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { api, type CertInput } from '../api'
import CredForm from '../components/CredForm.vue'
import FormRow from '../components/FormRow.vue'
import Modal from '../components/Modal.vue'
import NamesInput from '../components/NamesInput.vue'
import PickSelect from '../components/PickSelect.vue'
import { mobile } from '../lib/mobile'
import { T } from '../i18n'
import { isIP } from '../lib/validate'
import { data, dialogs, errText, providerById, refresh } from '../store'

const D = T.certDlg
type Source = 'acme' | 'upload' | 'self'

const step = ref<1 | 2 | 3>(1)
const source = ref<Source>('acme')
const busy = ref(false)
const tried = ref(false)
const submitErr = ref('')
const nameErr = ref('')
const createdId = ref('')
const credForm = ref<InstanceType<typeof CredForm>>()
const namesInput = ref<InstanceType<typeof NamesInput>>()

const f = reactive({
  names: [] as string[],
  tpl: '',
  credId: '',
  newCred: false,
  pem: '',
  key: '',
})

watch(
  () => dialogs.cert.open,
  (open) => {
    if (!open) return
    const preset = dialogs.cert.source
    source.value = preset || 'acme'
    step.value = preset ? 2 : 1
    busy.value = false
    tried.value = false
    submitErr.value = ''
    createdId.value = ''
    const names = [...dialogs.cert.names]
    Object.assign(f, {
      names,
      tpl: names[0] && !isIP(names[0]) ? names[0].split('.').slice(-2).join('.') : '',
      credId: data.creds.find((c) => c.last_test?.ok)?.id ?? data.creds[0]?.id ?? '',
      newCred: data.creds.length === 0,
      pem: '',
      key: '',
    })
  },
)

function close() {
  dialogs.cert.open = false
}

function applyTpl() {
  const d = f.tpl.trim().toLowerCase().replace(/^\*\./, '')
  if (!d) return
  for (const n of [`*.${d}`, d]) if (!f.names.includes(n)) f.names.push(n)
}

const ipNames = computed(() => f.names.filter(isIP))

const errors = computed(() => {
  const e: Record<string, string> = {}
  if (source.value !== 'upload' && !f.names.length) e.names = source.value === 'self' ? D.errSelfNames : D.errNames
  if (source.value === 'acme') {
    if (ipNames.value.length) e.names = D.ipNoAcme(ipNames.value[0])
    if (!f.newCred && !f.credId) e.cred = D.errCred
  }
  if (source.value === 'upload') {
    if (!f.pem.trim()) e.pem = D.errPem
    if (!f.key.trim()) e.key = D.errKey
  }
  return e
})

const credOptions = computed(() =>
  data.creds.map((c) => ({ value: c.id, label: c.name, provider: providerById.value.get(c.provider)?.name ?? c.provider })),
)

async function submit() {
  namesInput.value?.commit()
  await nextTick()
  tried.value = true
  submitErr.value = ''
  let credInput = null
  if (source.value === 'acme' && f.newCred) {
    credInput = credForm.value?.validate() ?? null
    if (!credInput) return
  }
  if (Object.keys(errors.value).length) return
  busy.value = true
  try {
    let input: CertInput
    if (source.value === 'acme') {
      let credId = f.credId
      if (credInput) {
        const c = await api.saveCredential(credInput)
        credId = c.id
        f.credId = c.id
        f.newCred = false
      }
      input = {
        source: 'acme',
        names: f.names,
        credential_id: credId,
      }
    } else if (source.value === 'upload') {
      input = { source: 'upload', cert_pem: f.pem, key_pem: f.key }
    } else {
      input = { source: 'self', names: f.names }
    }
    const c = await api.createCert(input)
    createdId.value = c.id
    await refresh()
    step.value = 3
  } catch (e) {
    submitErr.value = errText(e)
  }
  busy.value = false
}

async function pickFile(e: Event, target: 'pem' | 'key') {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (file) f[target] = await file.text()
  ;(e.target as HTMLInputElement).value = ''
}

const created = computed(() => data.certs.find((c) => c.id === createdId.value))
const now = ref(Date.now())
let tick: ReturnType<typeof setInterval> | undefined
watch(
  () => step.value === 3 && dialogs.cert.open,
  (on) => {
    if (on) tick = setInterval(() => (now.value = Date.now()), 1000)
    else if (tick) clearInterval(tick)
  },
)
function taskState(i: number): 'ok' | 'run' | 'wait' | 'fail' {
  const c = created.value
  if (!c) return 'wait'
  if (c.state === 'ok' || c.state === 'expiring') return 'ok'
  const cur = c.progress?.step ?? (c.state === 'failed' ? 0 : 1)
  if (c.state === 'failed') return i === 0 ? 'ok' : i === 1 ? 'fail' : 'wait'
  return i + 1 < cur ? 'ok' : i + 1 === cur ? 'run' : 'wait'
}
const waited = computed(() => {
  const c = created.value
  return c?.progress ? Math.max(0, Math.round((now.value - Date.parse(c.progress.since)) / 1000)) : 0
})

const nextLabel = computed(() => {
  if (step.value === 1) return T.common.next
  if (step.value === 2) return source.value === 'acme' ? D.start : T.common.save
  return source.value === 'acme' && created.value?.state === 'pending' ? D.background : T.common.done
})

function next() {
  if (step.value === 1) step.value = 2
  else if (step.value === 2) submit()
  else close()
}
</script>

<template>
  <Modal fixed :label-width="124" :open="dialogs.cert.open" :title="D.title" @close="close">
    <div class="steps">
      <div v-for="(s, i) in [D.s1, D.s2, D.s3]" :key="s" :class="{ on: step === i + 1, done: step > i + 1 }"><em>{{ i + 1 }}</em>{{ s }}</div>
    </div>

    <div v-if="step === 1" class="opts">
      <div v-for="o in (['acme', 'upload', 'self'] as const)" :key="o" :class="{ on: source === o }" @click="source = o">
        <span class="rd" />
        <div>
          <b>{{ D[o] }}</b>
          <span>{{ D[`${o}Desc`] }}</span>
        </div>
      </div>
    </div>

    <template v-else-if="step === 2">
      <template v-if="source === 'acme'">
        <FormRow :label="D.names" required top :tip="D.namesTip" :error="nameErr || (tried ? errors.names : '')">
          <NamesInput ref="namesInput" v-model="f.names" :placeholder="D.namesPh" :bad="tried && !!errors.names" @error="(e) => (nameErr = e)" />
          <div class="tpl">
            <input v-model="f.tpl" class="inp mono" :placeholder="D.tplPh" @keydown.enter.prevent="applyTpl" />
            <button class="btn sm" :title="D.tplHelp(f.tpl.trim() || D.tplPh)" @click="applyTpl">{{ D.tplBtn }}</button>
          </div>
        </FormRow>
        <FormRow :label="D.cred" required :error="tried && !f.newCred ? errors.cred : ''">
          <div class="row2">
            <PickSelect v-if="mobile" v-model="f.credId" class="grow" :options="credOptions.map((o) => ({ value: o.value, label: o.label, sub: o.provider }))" :title="D.cred" :disabled="f.newCred || !data.creds.length" :placeholder="D.credNone" />
            <el-select v-else v-model="f.credId" class="grow" :disabled="f.newCred || !data.creds.length" :placeholder="D.credNone">
              <el-option v-for="o in credOptions" :key="o.value" :value="o.value" :label="o.label">
                <span>{{ o.label }}</span><span class="optsub">{{ o.provider }}</span>
              </el-option>
            </el-select>
            <button class="btn newcred-btn" :class="{ on: f.newCred }" @click="f.newCred = !f.newCred">{{ D.credNew }}</button>
          </div>
        </FormRow>
        <div v-if="f.newCred" class="box newcred"><CredForm ref="credForm" /></div>
      </template>

      <template v-else-if="source === 'upload'">
        <FormRow :label="D.pem" required top :tip="D.pemTip" :error="tried ? errors.pem : ''">
          <textarea v-model="f.pem" class="inp" :class="{ bad: tried && errors.pem }" :placeholder="D.pemPh" spellcheck="false" />
          <label class="file">{{ D.pemFile }}<input type="file" accept=".pem,.crt,.cer" @change="pickFile($event, 'pem')" /></label>
        </FormRow>
        <FormRow :label="D.key" required top :tip="D.keyTip" :error="tried ? errors.key : ''">
          <textarea v-model="f.key" class="inp" :class="{ bad: tried && errors.key }" :placeholder="D.keyPh" spellcheck="false" autocomplete="off" />
          <label class="file">{{ D.pemFile }}<input type="file" accept=".pem,.key" @change="pickFile($event, 'key')" /></label>
        </FormRow>
      </template>

      <template v-else>
        <FormRow :label="D.selfNames" required top :tip="D.selfNamesHelp" :error="nameErr || (tried ? errors.names : '')">
          <NamesInput ref="namesInput" v-model="f.names" :placeholder="D.namesPh" :bad="tried && !!errors.names" @error="(e) => (nameErr = e)" />
        </FormRow>
        <FormRow>
          <span class="note">{{ D.selfBox }}</span>
          <a :href="api.rootCAUrl()" download="sitestation-root-ca.crt">{{ T.certs.downloadRoot }}</a>
        </FormRow>
      </template>

      <div v-if="submitErr" class="banner err" style="margin-top: 16px"><span class="bi">!</span><span>{{ submitErr }}</span></div>
    </template>

    <template v-else>
      <template v-if="source === 'acme'">
        <ul class="tasks">
          <li v-for="(t, i) in D.tasks" :key="t">
            <span class="s" :class="taskState(i)"><template v-if="taskState(i) === 'ok'">✓</template><template v-else-if="taskState(i) === 'fail'">✕</template><i v-else /></span>
            <div>
              {{ t }}
              <small v-if="i === 1 && created">_acme-challenge.{{ created.names[0].replace(/^\*\./, '') }}</small>
              <small v-if="i === 2 && taskState(i) === 'run'">{{ D.taskWait(waited) }}</small>
              <small v-if="i === 1 && taskState(i) === 'fail'" class="bad">{{ created?.error }}</small>
            </div>
          </li>
        </ul>
        <div v-if="created?.state === 'ok'" class="banner ok"><span class="bi">✓</span><span>{{ D.acmeOk }}</span></div>
      </template>
      <template v-else>
        <div class="banner ok"><span class="bi">✓</span><span>{{ D.savedOk }}</span></div>
        <div v-if="source === 'self'" class="selfroot">
          <span>{{ D.selfRoot }}</span>
          <a class="btn sm" :href="api.rootCAUrl()" download="sitestation-root-ca.crt">{{ T.certs.downloadRoot }}</a>
        </div>
      </template>
    </template>

    <template #footer>
      <button v-if="step !== 3" class="btn cancel" @click="close">{{ T.common.cancel }}</button>
      <button v-if="step === 2 && !dialogs.cert.source" class="btn" @click="step = 1">{{ T.common.prev }}</button>
      <button class="btn pri" :disabled="busy" @click="next">{{ nextLabel }}</button>
    </template>
  </Modal>
</template>

<style scoped>
.newcred-btn {
  height: 36px;
}
html.m .newcred-btn {
  height: 48px;
}
.optsub {
  margin-left: 8px;
  font-size: 12px;
  color: var(--text-3);
}
.steps {
  display: flex;
  gap: 10px;
  margin: 4px 0 28px;
}
.steps div {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--text-2);
  white-space: nowrap;
}
.steps div::after {
  content: '';
  flex: 1;
  height: 1px;
  background: var(--divider);
}
.steps div:last-child::after {
  display: none;
}
.steps em {
  font-style: normal;
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: 1px solid var(--border);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  flex: none;
}
.steps div.on {
  color: var(--text-0);
  font-weight: 600;
}
.steps div.on em {
  background: var(--primary);
  border-color: var(--primary);
  color: #fff;
}
.steps div.done em {
  border-color: var(--primary);
  color: var(--primary);
}
.opts {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-bottom: 8px;
}
.opts > div {
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 16px 18px;
  cursor: pointer;
  display: flex;
  gap: 12px;
  align-items: flex-start;
}
.opts .rd {
  width: 16px;
  height: 16px;
  border-radius: 50%;
  border: 1px solid var(--border);
  flex: none;
  margin-top: 2px;
}
.opts > div.on {
  border-color: var(--primary);
  background: var(--primary-bg);
}
.opts > div.on .rd {
  border: 5px solid var(--primary);
}
.opts b {
  display: block;
  font-weight: 600;
  margin-bottom: 4px;
  color: var(--text-0);
}
.opts span {
  font-size: 12px;
  color: var(--text-2);
  line-height: 1.6;
}
.tpl {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
}
.tpl .inp {
  width: 180px;
  height: 28px;
}
.full {
  width: 100%;
}
.note {
  font-size: 12px;
  color: var(--text-2);
  margin-right: 6px;
}
.grow {
  flex: 1;
}
.btn.on {
  border-color: var(--primary);
  color: var(--primary);
}
/* 新建凭据的框撑满整行，框里的标签、输入框和外面的落在同一列 */
.newcred {
  margin: -4px -16px 18px;
  /* 底部间距由最后一行自己的 margin 提供（flow-root 防止 margin 穿出框外），和顶部一样是 18px */
  display: flow-root;
  padding: 18px 16px 0;
}
.file {
  display: inline-block;
  margin-top: 6px;
  font-size: 12px;
  color: var(--primary);
  cursor: pointer;
}
.file input {
  display: none;
}
.tasks {
  list-style: none;
  margin: 0 0 16px;
  padding: 0;
}
.tasks li {
  display: flex;
  gap: 12px;
  padding: 14px 0;
  border-bottom: 1px solid var(--divider);
  font-size: 13px;
  color: var(--text-1);
}
.tasks li:last-child {
  border: 0;
}
.tasks .s {
  width: 18px;
  text-align: center;
  flex: none;
  font-weight: 700;
}
.tasks .s i {
  display: inline-block;
  width: 12px;
  height: 12px;
  border-radius: 50%;
  border: 1.5px solid currentColor;
  margin-top: 3px;
}
.tasks .run i {
  border-right-color: transparent;
  animation: spin 0.9s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
.tasks .ok {
  color: var(--success);
}
.tasks .run {
  color: var(--primary);
}
.tasks .wait {
  color: var(--text-3);
}
.tasks .fail {
  color: var(--danger);
}
.tasks small {
  display: block;
  color: var(--text-3);
  margin-top: 2px;
  font-size: 12px;
  font-family: var(--font);
}
.tasks small.bad {
  color: var(--danger);
}
.selfroot {
  margin-top: 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
  color: var(--text-2);
}

/* —— 手机 —— */
html.m .steps {
  margin: 0 0 20px;
  gap: 8px;
}
html.m .steps div {
  gap: 6px;
}
html.m .opts > div {
  border: 0;
  border-radius: 12px;
  background: var(--fill);
  padding: 16px;
}
html.m .opts > div.on {
  background: var(--primary-bg);
  box-shadow: inset 0 0 0 1px var(--primary);
}
html.m .opts b {
  font-size: 16px;
}
html.m .opts span {
  font-size: 13px;
}
html.m .tpl .inp {
  flex: 1;
  width: auto;
  height: 40px;
}
html.m .tpl .btn {
  height: 40px;
}
/* 手机：新建凭据的字段直接排在面板里，不再套一层底色框（面板本身就是一张卡片） */
html.m .newcred {
  margin: 0;
  padding: 0;
  border-radius: 0;
  background: none;
}
html.m .tasks li {
  font-size: 15px;
}
html.m .selfroot {
  flex-wrap: wrap;
}
</style>
