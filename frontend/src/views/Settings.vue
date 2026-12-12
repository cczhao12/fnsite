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
const agent = ref<any>(null)
const agentToken = ref('')
const nasIP = ref('')
const cfg = ref<any>(null)
const saving = ref(false)

async function load() {
  const [st, sn, ag] = await Promise.all([api.state(), api.snapshots(), api.agentState()])
  agent.value = ag
  Object.assign(form, st.settings || {})
  if (!form.notify) form.notify = { webhook: '', bark: '', telegram: '', on_renew: false, on_fail: true }
  snaps.value = sn.snapshots || []
}
onMounted(load)

async function save() {
  saving.value = true
  try {
    const r = await api.saveSettings({
      ...form,
      renew_days: Number(form.renew_days),
      log_keep_days: Number(form.log_keep_days),
      agent_port: Number(form.agent_port) || 18790,
      agent_issue_per_hour: Number(form.agent_issue_per_hour),
    })
    if (r.agent_token) {
      agentToken.value = r.agent_token
      toast('设置已保存；agent token 只显示这一次，请立刻复制')
    } else {
      toast('设置已保存')
    }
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

async function rotateToken() {
  if (!confirm('重新生成后，旧的 agent token 立即失效。继续？')) return
  try {
    const r = await api.rotateAgentToken()
    agentToken.value = r.token
    agent.value = r.state
    toast('新 token 已生成，只显示这一次')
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
    <div class="card-head"><h2 class="grow">本机 agent 接口</h2></div>
    <p class="small muted">
      给 NAS 上的脚本/Agent 用的写接口，只监听 127.0.0.1，需 Bearer token。默认关闭。
      它能改站点与证书，但不能导出私钥；证书申请每小时有上限。
    </p>
    <p class="row" style="align-items: center; gap: 12px">
      <span class="small muted">启用</span>
      <Toggle v-model="form.agent_api" />
      <span v-if="agent" class="badge" :class="agent.running ? 'ok' : 'off'">
        {{ agent.running ? '监听中 ' + agent.listen_addr : agent.enabled ? '未监听（' + (agent.last_error || '启动失败') + '）' : '未启用' }}
      </span>
      <span v-if="agent?.token_masked" class="small muted mono">token {{ agent.token_masked }}</span>
    </p>
    <div class="grid">
      <Field label="监听端口" hint="仅 127.0.0.1"><input v-model="form.agent_port" type="number" /></Field>
      <Field label="每小时签发上限" hint="0=默认5，负数=不限"><input v-model="form.agent_issue_per_hour" type="number" /></Field>
    </div>
    <div class="row">
      <button @click="rotateToken">生成 / 重置 token</button>
    </div>
    <div v-if="agentToken" style="margin-top: 10px">
      <p class="small" style="color: var(--warn)">这串 token 只显示这一次，请立刻复制保存：</p>
      <pre class="pre">{{ agentToken }}</pre>
      <button class="ghost" @click="copy(agentToken)">复制 token</button>
    </div>
    <pre class="pre" style="margin-top: 10px">curl -sS -X PUT "http://127.0.0.1:{{ form.agent_port }}/api/v1/sites/by-host/vv.example.com?dry_run=1" \
  -H "Authorization: Bearer &lt;token&gt;" -H 'Content-Type: application/json' \
  -d '{"name":"内网服务","enabled":true,"host":"vv.example.com","port":443,
       "upstreams":[{"url":"http://127.0.0.1:8000","weight":1}]}'</pre>
  </div>

  <div class="card">
    <div class="card-head"><h2 class="grow">历史版本（{{ snaps.length }}）</h2></div>
    <p class="small muted">每次修改前都会存一份快照，保留最近 20 份。</p>
    <div v-if="!snaps.length" class="empty">还没有快照（第一次修改配置后出现）</div>
    <table v-else class="tbl-cards">
      <thead><tr><th>时间</th><th>说明</th><th>站点/证书</th><th /></tr></thead>
      <tbody>
        <tr v-for="s in snaps" :key="s.id">
          <td class="num small" data-label="时间">{{ fmt(s.at) }}</td>
          <td class="small" data-label="说明">{{ s.note || '—' }}</td>
          <td class="num" data-label="站点/证书">{{ s.sites }} / {{ s.certs }}</td>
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
