<script setup lang="ts">
import { inject, onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import Field from '../components/Field.vue'
import Toggle from '../components/Toggle.vue'

const toast = inject<(m: string, e?: boolean) => void>('toast')!
const form = reactive<any>({
  acme_email: '',
  acme_staging: false,
  renew_days: 30,
  log_keep_days: 14,
  publish_share: false,
  notify: { webhook: '', bark: '', telegram: '', on_renew: false, on_fail: true },
})
const snaps = ref<any[]>([])
const nasIP = ref('')
const cfg = ref<any>(null)
const saving = ref(false)

async function load() {
  const [st, sn] = await Promise.all([api.state(), api.snapshots()])
  Object.assign(form, st.settings || {})
  if (!form.notify) form.notify = { webhook: '', bark: '', telegram: '', on_renew: false, on_fail: true }
  snaps.value = sn.snapshots || []
}
onMounted(load)

async function save() {
  saving.value = true
  try {
    await api.saveSettings({ ...form, renew_days: Number(form.renew_days), log_keep_days: Number(form.log_keep_days) })
    toast('设置已保存')
    await load()
  } catch (e: any) {
    toast(e.message, true)
  } finally {
    saving.value = false
  }
}

async function restore(s: any) {
  if (!confirm(`回滚到「${s.note || '该版本'}」之前的状态？`)) return
  try {
    await api.restoreSnapshot(s.id)
    toast('已回滚')
    await load()
  } catch (e: any) {
    toast(e.message, true)
  }
}

async function genConfig() {
  try {
    cfg.value = await api.clientConfig(nasIP.value || '')
  } catch (e: any) {
    toast(e.message, true)
  }
}
async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast('已复制')
  } catch {
    toast('复制失败', true)
  }
}
function fmt(ts: string) {
  return ts ? new Date(ts).toLocaleString() : ''
}
</script>

<template>
  <div class="card">
    <div class="card-head"><h2 class="grow">基础设置</h2></div>
    <div class="grid">
      <Field label="ACME 邮箱" hint="Let's Encrypt 到期提醒用">
        <input v-model="form.acme_email" placeholder="you@example.com" />
      </Field>
      <Field label="续期阈值（天）" hint="7–60">
        <input v-model="form.renew_days" type="number" />
      </Field>
      <Field label="访问日志保留（天）">
        <input v-model="form.log_keep_days" type="number" />
      </Field>
    </div>
    <p class="row" style="align-items: center; gap: 12px">
      <span class="small muted">使用 Let's Encrypt 测试环境（不消耗正式配额，证书不被浏览器信任）</span>
      <Toggle v-model="form.acme_staging" />
    </p>
    <p class="row" style="align-items: center; gap: 12px">
      <span class="small muted">把证书同步到「文件管理 › 应用文件 › fnsite › certs」供其它容器读取</span>
      <Toggle v-model="form.publish_share" />
    </p>

    <h2 style="margin: 14px 0 8px">通知</h2>
    <div class="grid">
      <Field label="Webhook" hint="POST {topic,text}"><input v-model="form.notify.webhook" placeholder="https://…" /></Field>
      <Field label="Bark" hint="https://api.day.app/你的key"><input v-model="form.notify.bark" /></Field>
      <Field label="Telegram" hint="token|chat_id"><input v-model="form.notify.telegram" /></Field>
    </div>
    <div class="modal-foot"><button class="primary" :disabled="saving" @click="save">保存设置</button></div>
  </div>

  <div class="card">
    <div class="card-head"><h2 class="grow">历史版本（{{ snaps.length }}）</h2></div>
    <p class="small muted">每次修改前都会存一份快照，保留最近 20 份。</p>
    <div v-if="!snaps.length" class="empty">还没有快照（第一次修改配置后出现）</div>
    <table v-else>
      <thead><tr><th>时间</th><th>说明</th><th>站点/证书</th><th /></tr></thead>
      <tbody>
        <tr v-for="s in snaps" :key="s.id">
          <td class="num small">{{ fmt(s.at) }}</td>
          <td class="small">{{ s.note || '—' }}</td>
          <td class="num">{{ s.sites }} / {{ s.certs }}</td>
          <td><button class="ghost" @click="restore(s)">回滚</button></td>
        </tr>
      </tbody>
    </table>
  </div>

  <div class="card">
    <div class="card-head"><h2 class="grow">客户端配置生成</h2></div>
    <p class="small muted">
      内网域名不在公网 DNS 里，需要在 AdGuard Home 做重写；开了代理的设备还要在 mihomo 里放行并固定 DNS。
    </p>
    <div class="row">
      <input v-model="nasIP" placeholder="NAS 内网 IP，例如 192.168.6.4" style="flex: 2" />
      <button @click="genConfig" style="flex: 1">生成</button>
    </div>
    <template v-if="cfg">
      <h2 style="margin: 12px 0 6px">AdGuard Home（AdGuardHome.yaml）</h2>
      <pre class="pre">{{ cfg.adguard_rewrites }}</pre>
      <button class="ghost" @click="copy(cfg.adguard_rewrites)">复制</button>
      <h2 style="margin: 12px 0 6px">mihomo / Clash</h2>
      <pre class="pre">{{ cfg.mihomo }}</pre>
      <button class="ghost" @click="copy(cfg.mihomo)">复制</button>
      <p class="small" style="color: var(--warn)">{{ cfg.note }}</p>
    </template>
  </div>
</template>
