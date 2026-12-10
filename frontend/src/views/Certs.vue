<script setup lang="ts">
import { computed, inject, onMounted, reactive, ref } from 'vue'
import { api, certExportURL, selfCAURL } from '../api'
import Modal from '../components/Modal.vue'
import Field from '../components/Field.vue'
import Toggle from '../components/Toggle.vue'

const toast = inject<(m: string, e?: boolean) => void>('toast')!
const certs = ref<any[]>([])
const creds = ref<any[]>([])
const providers = ref<any[]>([])
const err = ref('')

const showNew = ref<'' | 'acme' | 'import' | 'self'>('')
const saving = ref(false)
const form = reactive<any>({ name: '', names: '', cred_id: '', publish: false, cert: '', key: '', importNames: '', selfNames: '' })
const editingCred = ref<any>(null)
const showCred = ref(false)

async function load() {
  try {
    const [c, cr, p] = await Promise.all([api.certificates(), api.credentials(), api.providers()])
    certs.value = c.certificates || []
    creds.value = cr.credentials || []
    providers.value = p.providers || []
  } catch (e: any) {
    err.value = e.message
  }
}
onMounted(load)

const providerLabel = computed(() => {
  const m: Record<string, string> = {}
  for (const p of providers.value) m[p.name] = p.label
  return m
})
const currentProvider = computed(() => providers.value.find((p: any) => p.name === editingCred.value?.provider))
const currentFields = computed(() => (showNew.value === 'acme' ? providers.value.find((p) => p.name === credForm.provider)?.fields : []))

const credForm = reactive<any>({ id: '', name: '', provider: 'cloudflare', fields: {} as Record<string, string>, domain: '' })

function splitNames(text: string) {
  return (text || '')
    .split(/[\s,，]+/)
    .map((x) => x.trim())
    .filter(Boolean)
}

function openAcme() {
  form.name = ''
  form.names = ''
  form.cred_id = creds.value[0]?.id || ''
  form.publish = false
  showNew.value = 'acme'
}

async function doIssue() {
  if (!form.name || !splitNames(form.names).length) return toast('名称与域名必填', true)
  if (!form.cred_id) return toast('请选择 DNS 凭据', true)
  saving.value = true
  try {
    await api.issueCert({ name: form.name, names: splitNames(form.names), credential_id: form.cred_id, publish_share: form.publish })
    toast('已提交申请，通常 30–60 秒完成')
    showNew.value = ''
    await load()
  } catch (e: any) {
    toast(e.message, true)
  } finally {
    saving.value = false
  }
}

async function doImport() {
  if (!form.name || !form.cert || !form.key) return toast('名称、证书、私钥必填', true)
  saving.value = true
  try {
    await api.importCert({ name: form.name, cert_pem: form.cert, key_pem: form.key, names: splitNames(form.importNames) })
    toast('已导入')
    showNew.value = ''
    await load()
  } catch (e: any) {
    toast(e.message, true)
  } finally {
    saving.value = false
  }
}

async function doSelfSign() {
  if (!form.name || !splitNames(form.selfNames).length) return toast('名称与域名必填', true)
  saving.value = true
  try {
    await api.selfSign({ name: form.name, names: splitNames(form.selfNames) })
    toast('已生成自签证书')
    showNew.value = ''
    await load()
  } catch (e: any) {
    toast(e.message, true)
  } finally {
    saving.value = false
  }
}

async function retry(c: any) {
  try {
    await api.retryCert(c.id)
    toast('已重新提交签发')
    await load()
  } catch (e: any) {
    toast(e.message, true)
  }
}
async function removeCert(c: any) {
  if (!confirm(`删除证书 ${c.name}？`)) return
  try {
    await api.deleteCert(c.id)
    toast('已删除')
    await load()
  } catch (e: any) {
    toast(e.message, true)
  }
}
function exportCert(c: any) {
  const name = prompt(`导出包含私钥。请输入证书名称「${c.name}」以确认：`)
  if (name !== c.name) {
    if (name !== null) toast('名称不匹配，已取消', true)
    return
  }
  window.location.href = certExportURL(c.id, name)
}

function openCred(c?: any) {
  if (c) {
    credForm.id = c.id
    credForm.name = c.name
    credForm.provider = c.provider
    credForm.fields = {}
    const used = certs.value.find((x: any) => x.credential_id === c.id)
    credForm.domain = used?.names?.[0] || ''
  } else {
    credForm.id = ''
    credForm.name = ''
    credForm.provider = 'cloudflare'
    credForm.fields = {}
    credForm.domain = ''
  }
  showCred.value = true
}

async function saveCred() {
  if (!credForm.name) return toast('请填写名称', true)
  try {
    const r = credForm.id
      ? await api.updateCredential(credForm.id, { name: credForm.name, provider: credForm.provider, fields: credForm.fields, domain: credForm.domain })
      : await api.createCredential({ name: credForm.name, provider: credForm.provider, fields: credForm.fields, domain: credForm.domain })
    if (r?.tested === false) {
      toast('已保存，未测试（填写测试域名后可验证写权限）')
    } else if (r?.test_ok === false) {
      toast('已保存，但 DNS 写测试失败：' + (r.test_error || '请检查签名与权限'), true)
    } else {
      toast('已保存，DNS 写测试通过')
    }
    showCred.value = false
    await load()
  } catch (e: any) {
    toast(e.message, true)
  }
}
async function delCred(c: any) {
  if (!confirm(`删除凭据 ${c.name}？`)) return
  try {
    await api.deleteCredential(c.id)
    toast('已删除')
    await load()
  } catch (e: any) {
    toast(e.message, true)
  }
}
async function testCred(c: any) {
  const used = certs.value.find((x: any) => x.credential_id === c.id)
  const domain = prompt('用哪个域名测试 DNS 写权限？（该域需托管在此服务商）', used?.names?.[0] || '')
  try {
    const r = await api.testCredential(c.id, domain || '')
    toast(r.ok ? `连通正常（${r.latency_ms} ms）` : r.error, !r.ok)
    await load()
  } catch (e: any) {
    toast(e.message, true)
  }
}

function days(d: any): number {
  if (!d) return 0
  return Math.floor((new Date(d).getTime() - Date.now()) / 86400000)
}
function cls(d: number) {
  return d < 0 ? 'err' : d <= 7 ? 'err' : d <= 30 ? 'warn' : 'ok'
}
</script>

<template>
  <div class="card">
    <div class="card-head">
      <h2 class="grow">证书（{{ certs.length }}）</h2>
      <button @click="openAcme">申请</button>
      <button @click="showNew = 'import'">导入</button>
      <button @click="showNew = 'self'">自签</button>
    </div>
    <p v-if="err" class="small" style="color: var(--danger)">{{ err }}</p>
    <div v-if="!certs.length" class="empty">还没有证书。</div>
    <div v-for="c in certs" :key="c.id" class="card" style="margin-bottom: 10px">
      <div class="card-head">
        <span class="mono" style="font-size: 15px">{{ c.name }}</span>
        <span class="badge" :class="c.status === 'valid' ? 'ok' : c.status === 'error' ? 'err' : 'warn'">
          {{ c.status === 'valid' ? '有效' : c.status === 'error' ? '失败' : '签发中' }}
        </span>
        <span class="spacer" style="flex: 1" />
        <button v-if="c.source === 'acme'" class="ghost" @click="retry(c)">重试</button>
        <button class="ghost" @click="exportCert(c)">导出</button>
        <button class="ghost danger" @click="removeCert(c)">删除</button>
      </div>
      <p class="small mono" style="margin: 0">申请：{{ (c.names || []).join(', ') }}</p>
      <p class="small mono" style="margin: 0" :style="c.san_ok ? '' : 'color: var(--danger)'">
        实际：{{ (c.san_actual || []).join(', ') || '（尚未签发）' }} {{ c.san_ok ? '' : ' ← SAN 不完整' }}
      </p>
      <p class="small muted" style="margin: 0">
        <span v-if="c.not_after">到期 {{ new Date(c.not_after).toLocaleString() }}（</span>
        <span v-if="c.not_after" class="badge" :class="cls(days(c.not_after))">剩 {{ days(c.not_after) }} 天</span>
        <span v-if="c.not_after">）</span>
        <span v-if="c.job"> · {{ c.job }}</span>
        <span v-if="c.last_error" style="color: var(--danger)"> · {{ c.last_error }}</span>
      </p>
    </div>
    <p class="small"><a :href="selfCAURL">下载内置根证书（自签证书用）</a></p>
  </div>

  <div class="card">
    <div class="card-head">
      <h2 class="grow">DNS 凭据（{{ creds.length }}）</h2>
      <button class="primary" @click="openCred()">新增凭据</button>
    </div>
    <div v-if="!creds.length" class="empty">还没有凭据。申请证书前需要先加一份。</div>
    <div v-for="c in creds" :key="c.id" class="row" style="justify-content: space-between; align-items: center; padding: 6px 0; border-bottom: 1px solid var(--line)">
      <span>
        <strong style="font-weight: 500">{{ c.name }}</strong>
        <span class="small muted"> · {{ providerLabel[c.provider] || c.provider }}</span>
        <span v-if="c.last_test" class="badge" :class="c.last_test.ok ? 'ok' : 'err'" style="margin-left: 6px">
          {{ c.last_test.ok ? '测试通过 ' + c.last_test.latency_ms + 'ms' : '测试失败' }}
        </span>
      </span>
      <span>
        <button class="ghost" @click="testCred(c)">测试</button>
        <button class="ghost" @click="openCred(c)">编辑</button>
        <button class="ghost danger" @click="delCred(c)">删除</button>
      </span>
    </div>
  </div>

  <Modal v-if="showNew === 'acme'" title="申请证书（DNS-01）" @close="showNew = ''">
    <Field label="名称"><input v-model="form.name" placeholder="主域" /></Field>
    <Field label="域名" hint="一行一个；泛域名写 *.example.com">
      <textarea v-model="form.names" placeholder="example.com&#10;*.example.com" />
    </Field>
    <Field label="DNS 凭据">
      <select v-model="form.cred_id">
        <option value="">请选择</option>
        <option v-for="c in creds" :key="c.id" :value="c.id">{{ c.name }}（{{ providerLabel[c.provider] }}）</option>
      </select>
    </Field>
    <p class="row" style="align-items: center"><span class="small muted">同步到文件管理共享目录</span><Toggle v-model="form.publish" /></p>
    <div class="modal-foot">
      <button @click="showNew = ''">取消</button>
      <button class="primary" :disabled="saving" @click="doIssue">开始申请</button>
    </div>
  </Modal>

  <Modal v-if="showNew === 'import'" title="导入证书" @close="showNew = ''">
    <Field label="名称"><input v-model="form.name" /></Field>
    <Field label="证书链 PEM" hint="fullchain"><textarea v-model="form.cert" placeholder="-----BEGIN CERTIFICATE-----" /></Field>
    <Field label="私钥 PEM"><textarea v-model="form.key" placeholder="-----BEGIN PRIVATE KEY-----" /></Field>
    <Field label="域名（可选）" hint="留空则用证书里的 SAN"><input v-model="form.importNames" placeholder="example.com, *.example.com" /></Field>
    <div class="modal-foot">
      <button @click="showNew = ''">取消</button>
      <button class="primary" :disabled="saving" @click="doImport">导入</button>
    </div>
  </Modal>

  <Modal v-if="showNew === 'self'" title="创建自签证书" @close="showNew = ''">
    <Field label="名称"><input v-model="form.name" /></Field>
    <Field label="域名" hint="一行一个"><textarea v-model="form.selfNames" placeholder="nas.local" /></Field>
    <p class="small muted">自签证书需要把根证书装到客户端，否则浏览器会告警。</p>
    <div class="modal-foot">
      <button @click="showNew = ''">取消</button>
      <button class="primary" :disabled="saving" @click="doSelfSign">生成</button>
    </div>
  </Modal>

  <Modal v-if="showCred" :title="credForm.id ? '编辑凭据' : '新增 DNS 凭据'" @close="showCred = false">
    <Field label="名称"><input v-model="credForm.name" placeholder="例如 Cloudflare 主域" /></Field>
    <Field label="服务商">
      <select v-model="credForm.provider">
        <option v-for="p in providers" :key="p.name" :value="p.name">{{ p.label }}</option>
      </select>
    </Field>
    <p class="small muted">{{ (providers.find((p) => p.name === credForm.provider) || {}).doc_hint }}</p>
    <Field label="测试用域名" hint="该域需托管在所选服务商">
      <input v-model="credForm.domain" placeholder="example.com" />
    </Field>
    <Field
      v-for="f in (providers.find((p) => p.name === credForm.provider) || {}).fields || []"
      :key="f.key"
      :label="f.label"
      :hint="f.hint"
    >
      <input
        v-model="credForm.fields[f.key]"
        :type="f.secret ? 'password' : 'text'"
        :placeholder="credForm.id ? '留空表示不修改' : ''"
        autocomplete="new-password"
      />
    </Field>
    <div class="modal-foot">
      <button @click="showCred = false">取消</button>
      <button class="primary" @click="saveCred">保存并测试</button>
    </div>
  </Modal>
</template>
