<script setup lang="ts">
import { inject, onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import Modal from '../components/Modal.vue'
import Field from '../components/Field.vue'
import Toggle from '../components/Toggle.vue'

const toast = inject<(m: string, e?: boolean) => void>('toast')!
const sites = ref<any[]>([])
const certs = ref<any[]>([])
const err = ref('')
const editing = ref<any>(null)
const saving = ref(false)
const probe = ref<any>(null)
const showAdvanced = ref(false)

const blank = () => ({
  id: '',
  name: '',
  host: '',
  port: 443,
  httpPort: 0,
  enabled: true,
  upstreams: [{ url: 'http://127.0.0.1:8000', weight: 1 }],
  lb: 'round_robin',
  health: { path: '', interval: '30s', timeout: '5s', expect: 200 },
  tls: { mode: 'auto', cert_id: '' },
  bodyLimitMB: 525,
  clientIPHeader: 'x-forwarded-for',
  ws: 'auto',
  hsts: false,
  hstsMaxAge: 31536000,
  hstsSubdomains: false,
  acl: { mode: 'off', cidrsText: '' },
  routes: [],
})

async function load() {
  try {
    const [s, st] = await Promise.all([api.sites(), api.state()])
    sites.value = s.sites || []
    certs.value = (st.certificates || []).filter((c: any) => c.status === 'valid')
  } catch (e: any) {
    err.value = e.message
  }
}
onMounted(load)

function openCreate() {
  editing.value = blank()
  showAdvanced.value = false
}
function openEdit(s: any) {
  editing.value = {
    ...JSON.parse(JSON.stringify(s)),
    httpPort: s.http_port ?? 0,
    bodyLimitMB: s.body_limit_mb ?? 525,
    clientIPHeader: s.client_ip_header ?? 'x-forwarded-for',
    hstsMaxAge: s.hsts_max_age ?? 31536000,
    hstsSubdomains: !!s.hsts_subdomains,
    tls: { mode: s.tls?.mode || 'auto', cert_id: s.tls?.cert_id || '' },
    health: s.health || { path: '', interval: '30s', timeout: '5s', expect: 200 },
    acl: { mode: s.acl?.mode || 'off', cidrsText: (s.acl?.cidrs || []).join(', ') },
    routes: (s.routes || []).map((r: any) => ({ path: r.path, url: r.upstreams?.[0]?.url || '' })),
  }
  showAdvanced.value = true
}

function payload(f: any) {
  const cidrs = (f.acl.cidrsText || '')
    .split(/[,，\s]+/)
    .map((x: string) => x.trim())
    .filter(Boolean)
  return {
    name: f.name,
    enabled: f.enabled !== false,
    host: f.host,
    port: Number(f.port),
    http_port: Number(f.httpPort) || 0,
    upstreams: (f.upstreams || []).filter((u: any) => u.url).map((u: any) => ({ url: u.url, weight: Number(u.weight) || 1 })),
    lb: f.lb,
    health: f.health?.path ? { ...f.health, expect: Number(f.health.expect) || 200 } : null,
    tls: { mode: f.tls.mode, cert_id: f.tls.mode === 'pinned' ? f.tls.cert_id : '' },
    body_limit_mb: Number(f.bodyLimitMB) || 0,
    client_ip_header: f.clientIPHeader,
    ws: f.ws,
    hsts: !!f.hsts,
    hsts_max_age: Number(f.hstsMaxAge) || 31536000,
    hsts_subdomains: !!f.hstsSubdomains,
    acl: cidrs.length ? { mode: f.acl.mode === 'deny' ? 'deny' : 'allow', cidrs } : null,
    routes: (f.routes || [])
      .filter((r: any) => r.path && r.url)
      .map((r: any) => ({ path: r.path, upstreams: [{ url: r.url, weight: 1 }] })),
  }
}

async function save() {
  if (!editing.value.name || !editing.value.host) return toast('名称和域名必填', true)
  saving.value = true
  try {
    const body = payload(editing.value)
    if (editing.value.id) await api.updateSite(editing.value.id, body)
    else await api.createSite(body)
    toast('已保存')
    editing.value = null
    await load()
  } catch (e: any) {
    toast(e.message, true)
  } finally {
    saving.value = false
  }
}

async function toggle(s: any) {
  try {
    await api.toggleSite(s.id, !s.enabled)
    await load()
  } catch (e: any) {
    toast(e.message, true)
  }
}
// 内部主机名（localhost、nas 等）：承载系统流量，删除会整条链路下线，只允许停用
function isInternal(s: any) {
  const h = String(s.host || '')
  return h.length > 0 && !h.includes('.')
}

async function remove(s: any) {
  if (isInternal(s)) {
    alert(`站点 ${s.host} 是系统流量依赖的内部主机名站点（如 fnOS FN Connect 本地跳按 Host=${s.host} 路由）。\n删除会导致整条外部链路下线，且不易察觉。\n如需停用，请关闭上面的「启用」开关。`)
    return
  }
  if (!confirm(`删除站点 ${s.host}？`)) return
  try {
    await api.deleteSite(s.id)
    toast('已删除')
    await load()
  } catch (e: any) {
    toast(e.message, true)
  }
}
async function runProbe(s: any) {
  probe.value = { site: s.host, loading: true, results: [] }
  try {
    const r = await api.probeSite(s.id)
    probe.value = { site: s.host, loading: false, results: r.results }
  } catch (e: any) {
    probe.value = { site: s.host, loading: false, results: [], error: e.message }
  }
}
</script>

<template>
  <div class="card">
    <div class="card-head">
      <h2 class="grow">站点（{{ sites.length }}）</h2>
      <button class="primary" @click="openCreate">新建站点</button>
    </div>
    <p v-if="err" class="small" style="color: var(--danger)">{{ err }}</p>
    <div v-if="!sites.length" class="empty">还没有站点。</div>
    <div v-for="s in sites" :key="s.id" class="card" style="margin-bottom: 10px">
      <div class="card-head">
        <Toggle :model-value="s.enabled" @update:model-value="toggle(s)" />
        <span class="mono" style="font-size: 15px">{{ s.host }}<span class="muted">:{{ s.port }}</span></span>
        <span v-if="isInternal(s)" class="badge warn" title="系统流量依赖：fnOS FN Connect 等本地跳按此 Host 路由，删除会导致外部链路下线">系统流量依赖</span>
        <span class="spacer" style="flex: 1" />
        <button class="ghost" @click="runProbe(s)">测上游</button>
        <button class="ghost" @click="openEdit(s)">编辑</button>
        <button v-if="!isInternal(s)" class="ghost danger" @click="remove(s)">删除</button>
        <button v-else class="ghost" disabled title="系统流量依赖站点不允许删除，请用「启用」开关停用">删除（受保护）</button>
      </div>
      <p class="small muted mono" style="margin: 0">
        → {{ (s.upstreams || []).map((u: any) => u.url).join(' , ') }}
        <span v-if="s.routes?.length"> · 路径分流 {{ s.routes.length }} 条</span>
        <span v-if="s.tls?.mode === 'pinned'"> · 绑定证书</span>
        <span v-if="s.acl?.cidrs?.length"> · IP 限制 {{ s.acl.cidrs.length }} 条</span>
      </p>
    </div>
  </div>

  <Modal v-if="editing" :title="editing.id ? '编辑站点' : '新建站点'" wide @close="editing = null">
    <div class="grid">
      <Field label="名称"><input v-model="editing.name" placeholder="例如 密码库" /></Field>
      <Field label="域名" hint="不含通配符"><input v-model="editing.host" placeholder="vv.example.com" /></Field>
      <Field label="HTTPS 端口" hint="通常 443"><input v-model="editing.port" type="number" /></Field>
      <Field label="HTTP 跳转端口" hint="0 表示不开启"><input v-model="editing.httpPort" type="number" /></Field>
    </div>

    <Field label="上游地址" hint="NAS 内的 127.0.0.1:端口 或局域网 IP:端口">
      <div v-for="(u, i) in editing.upstreams" :key="i" class="row" style="margin-bottom: 6px">
        <input v-model="u.url" style="flex: 3" placeholder="http://127.0.0.1:8000" />
        <input v-model="u.weight" type="number" style="flex: 1" title="权重" />
        <button class="ghost danger" @click="editing.upstreams.splice(i, 1)">移除</button>
      </div>
      <button @click="editing.upstreams.push({ url: '', weight: 1 })">添加上游</button>
    </Field>

    <div class="grid">
      <Field label="证书">
        <select v-model="editing.tls.mode">
          <option value="auto">自动匹配</option>
          <option value="pinned">指定证书</option>
        </select>
      </Field>
      <Field v-if="editing.tls.mode === 'pinned'" label="选择证书">
        <select v-model="editing.tls.cert_id">
          <option value="">请选择</option>
          <option v-for="c in certs" :key="c.id" :value="c.id">{{ c.name }}（{{ c.names.join(', ') }}）</option>
        </select>
      </Field>
    </div>

    <button class="ghost" @click="showAdvanced = !showAdvanced">{{ showAdvanced ? '收起高级选项' : '展开高级选项' }}</button>

    <div v-if="showAdvanced" style="margin-top: 10px">
      <div class="grid">
        <Field label="负载均衡">
          <select v-model="editing.lb">
            <option value="round_robin">轮询</option>
            <option value="weighted_round_robin">加权轮询</option>
            <option value="least_conn">最少连接</option>
            <option value="ip_hash">按 IP 哈希</option>
            <option value="first">固定第一个</option>
          </select>
        </Field>
        <Field label="请求体上限（MB）"><input v-model="editing.bodyLimitMB" type="number" /></Field>
        <Field label="客户端 IP 头">
          <select v-model="editing.clientIPHeader">
            <option value="x-forwarded-for">X-Forwarded-For</option>
            <option value="x-real-ip">X-Real-IP</option>
            <option value="none">不添加</option>
          </select>
        </Field>
        <Field label="WebSocket">
          <select v-model="editing.ws">
            <option value="auto">自动透传</option>
            <option value="off">关闭</option>
          </select>
        </Field>
      </div>

      <div class="row" style="align-items: center; gap: 12px; margin-bottom: 10px">
        <span class="small muted">HSTS</span>
        <Toggle v-model="editing.hsts" />
        <template v-if="editing.hsts">
          <input v-model="editing.hstsMaxAge" type="number" style="width: 130px" />
          <label class="small"><input v-model="editing.hstsSubdomains" type="checkbox" style="width: auto" /> 含子域</label>
        </template>
      </div>

      <Field label="健康检查路径" hint="留空则不检查">
        <input v-model="editing.health.path" placeholder="/alive" />
      </Field>

      <div class="grid">
        <Field label="IP 限制模式">
          <select v-model="editing.acl.mode">
            <option value="off">不限制</option>
            <option value="allow">仅允许下列网段</option>
            <option value="deny">拒绝下列网段</option>
          </select>
        </Field>
        <Field label="CIDR / IP" hint="逗号或空格分隔">
          <input v-model="editing.acl.cidrsText" placeholder="192.168.6.0/24" />
        </Field>
      </div>

      <Field label="路径分流">
        <div v-for="(r, i) in editing.routes" :key="i" class="row" style="margin-bottom: 6px">
          <input v-model="r.path" style="flex: 1" placeholder="/api/*" />
          <input v-model="r.url" style="flex: 2" placeholder="http://127.0.0.1:9000" />
          <button class="ghost danger" @click="editing.routes.splice(i, 1)">移除</button>
        </div>
        <button @click="editing.routes.push({ path: '', url: '' })">添加规则</button>
      </Field>
    </div>

    <div class="modal-foot">
      <button @click="editing = null">取消</button>
      <button class="primary" :disabled="saving" @click="save">{{ saving ? '保存中…' : '保存' }}</button>
    </div>
  </Modal>

  <Modal v-if="probe" :title="'上游连通性 · ' + probe.site" @close="probe = null">
    <p v-if="probe.loading" class="muted">测试中…</p>
    <p v-else-if="probe.error" style="color: var(--danger)">{{ probe.error }}</p>
    <table v-else>
      <thead><tr><th>上游</th><th>结果</th><th>耗时</th></tr></thead>
      <tbody>
        <tr v-for="(r, i) in probe.results" :key="i">
          <td class="mono small">{{ r.url }}</td>
          <td>
            <span class="badge" :class="r.ok ? 'ok' : 'err'">{{ r.ok ? 'HTTP ' + (r.status || '') : '失败' }}</span>
            <span class="small" style="color: var(--danger)"> {{ r.error }}</span>
          </td>
          <td class="num">{{ r.ms }} ms</td>
        </tr>
      </tbody>
    </table>
  </Modal>
</template>
