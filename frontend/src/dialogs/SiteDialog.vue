<script setup lang="ts">
import { ElMessage, ElMessageBox } from 'element-plus'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { api, type Proto, type SiteInput } from '../api'
import { ApiError } from '../api/http'
import FormRow from '../components/FormRow.vue'
import Modal from '../components/Modal.vue'
import Tip from '../components/Tip.vue'
import Toggle from '../components/Toggle.vue'
import { T } from '../i18n'
import { covering } from '../lib/cert'
import { certChoices } from '../lib/certopts'
import { pickDir } from '../lib/host'
import { dirError, hostError, isIP, portError, portErrors, upstreamHostError } from '../lib/validate'
import { data, dialogs, errText, openCert, refresh, run } from '../store'

const D = T.siteDlg

const f = reactive({
  id: '',
  name: '',
  host: '',
  proto: 'http' as Proto,
  port: '80',
  redirect: false,
  kind: 'proxy' as 'proxy' | 'dir',
  // 目的地分成协议、主机、端口（和群晖一样），保存时拼成 http(s)://主机:端口
  upProto: 'http' as Proto,
  upHost: '',
  upPort: '',
  dir: '',
  browse: true,
  readme: true,
  hsts: false,
  mtls: false,
  cert_id: '',
  enabled: true,
})
const tried = ref(false)
const saving = ref(false)

const isEdit = computed(() => !!f.id)
const defPort = (p: Proto) => String(p === 'https' ? (data.settings?.default_https_port ?? 443) : (data.settings?.default_http_port ?? 80))

watch(
  () => dialogs.site.open,
  (open) => {
    if (!open) return
    tried.value = false
    const s = data.sites.find((x) => x.id === dialogs.site.id)
    if (!s) {
      Object.assign(f, {
        id: '', name: '', host: '', proto: 'http', port: defPort('http'), redirect: false,
        kind: 'proxy', upProto: 'http', upHost: '', upPort: '', dir: '', browse: true, readme: true, hsts: false, mtls: false, cert_id: '', enabled: true,
      })
      return
    }
    Object.assign(f, {
      id: s.id, name: s.name, host: s.host, proto: s.proto, port: String(s.port),
      redirect: s.redirect,
      kind: s.kind, ...splitUpstream(s.upstream), dir: s.dir, browse: s.browse, readme: !s.no_readme, hsts: s.hsts, mtls: !!s.mtls, cert_id: s.cert_id, enabled: s.enabled,
    })
  },
)

function splitUpstream(u: string) {
  const m = /^(https?):\/\/(\[[^\]]+\]|[^/:]+):(\d+)/.exec(u)
  if (!m) return { upProto: 'http' as Proto, upHost: '', upPort: '' }
  return { upProto: m[1] as Proto, upHost: m[2].replace(/^\[|\]$/g, ''), upPort: m[3] }
}

function joinUpstream(): string {
  const h = f.upHost.trim()
  return `${f.upProto}://${h.includes(':') ? `[${h}]` : h}:${f.upPort.trim()}`
}

// 切换协议时，端口还是默认值就跟着换（HTTP 80 ↔ HTTPS 443），手动改过的不动
function setProto(p: Proto) {
  if (p === f.proto) return
  if (f.port === defPort(f.proto)) f.port = defPort(p)
  f.proto = p
}

function close() {
  dialogs.site.open = false
}

const isHttps = computed(() => f.proto === 'https')
const host = computed(() => f.host.trim())
const hostOk = computed(() => !hostError(host.value))

const coverList = computed(() => (hostOk.value ? covering(data.certs, host.value) : []))
const certOptions = computed(() => certChoices(host.value, hostOk.value, data.certs, f.cert_id))
// el-select 把空字符串当成“没选”，所以“自动”在下拉里用 auto 表示
const certSel = computed({
  get: () => f.cert_id || 'auto',
  set: (v: string) => (f.cert_id = v === 'auto' ? '' : v),
})
const noCover = computed(() => hostOk.value && coverList.value.length === 0)
const hostIsIP = computed(() => isIP(host.value))

// 保存时发现被别的程序占用的端口：标在对应的行上，改了端口或跳转设置就清掉
const busy = ref<{ port: number; msg: string } | null>(null)
watch(() => [f.proto, f.port, f.redirect], () => (busy.value = null))

const errors = computed(() => {
  const hostErr = hostError(host.value)
  return {
    host: hostErr,
    port: hostErr ? '' : (portErrors(input(), data.sites)[0] ?? ''),
    target: f.kind === 'proxy' ? upstreamHostError(f.upHost.trim()) || (portError(Number(f.upPort)) ? T.v.upstreamPort : '') : dirError(f.dir.trim()),
  }
})
const picking = ref(false)
async function chooseDir() {
  picking.value = true
  try {
    const p = await pickDir()
    if (p) f.dir = p
  } catch (e) {
    ElMessage.error(errText(e))
  } finally {
    picking.value = false
  }
}

// 占用提示只用来显示，不挡住再次保存（端口可能已经在别处腾出来了）
const busyOnPort = computed(() => (busy.value && busy.value.port === Number(f.port) ? busy.value.msg : ''))
const busyOnOptions = computed(() => (busy.value && busy.value.port !== Number(f.port) ? busy.value.msg : ''))

const hasError = computed(() => Object.values(errors.value).some(Boolean))

function input(): SiteInput {
  return {
    id: f.id || undefined,
    name: f.name.trim(),
    host: host.value.toLowerCase(),
    proto: f.proto,
    port: Number(f.port),
    redirect: isHttps.value && f.redirect,
    kind: f.kind,
    upstream: f.kind === 'proxy' ? joinUpstream() : '',
    dir: f.kind === 'dir' ? f.dir.trim() : '',
    browse: f.kind === 'dir' && f.browse,
    no_readme: f.kind === 'dir' && f.browse && !f.readme,
    hsts: isHttps.value && f.hsts,
    mtls: isHttps.value && f.mtls,
    cert_id: isHttps.value ? f.cert_id : '',
    enabled: f.enabled,
  }
}

async function save() {
  tried.value = true
  if (hasError.value) {
    await nextTick()
    document.querySelector('.st-mask .err')?.scrollIntoView({ block: 'center', behavior: 'smooth' })
    return
  }
  saving.value = true
  try {
    await api.saveSite(input())
    ElMessage.success(D.saved(host.value))
    await refresh()
    close()
  } catch (e) {
    if (e instanceof ApiError && e.port) busy.value = { port: e.port, msg: e.message }
    else ElMessage.error(errText(e))
  } finally {
    saving.value = false
  }
}

async function remove() {
  try {
    await ElMessageBox.confirm(D.removeConfirm(f.host), D.removeTitle, {
      confirmButtonText: T.common.delete,
      cancelButtonText: T.common.cancel,
      confirmButtonClass: 'el-button--danger',
      type: 'warning',
    })
  } catch {
    return
  }
  if (await run(() => api.deleteSite(f.id), T.common.deleted)) {
    await refresh()
    close()
  }
}
</script>

<template>
  <Modal fixed :open="dialogs.site.open" :title="isEdit ? D.titleEdit : D.titleNew" @close="close">
    <FormRow :label="D.name">
      <input v-model="f.name" class="inp" :placeholder="D.namePh" />
    </FormRow>

    <h4 class="sec">{{ D.source }}</h4>
    <FormRow :label="D.addr" required :tip="D.hostTip" :error="(tried ? errors.host || errors.port : '') || busyOnPort">
      <div class="up">
        <el-select :model-value="f.proto" class="upp" @update:model-value="setProto">
          <el-option label="HTTP" value="http" />
          <el-option label="HTTPS" value="https" />
        </el-select>
        <input v-model="f.host" class="inp mono" :class="{ bad: tried && errors.host }" :placeholder="D.hostPh" spellcheck="false" />
        <span class="colon">:</span>
        <input v-model="f.port" class="inp mono upport" :class="{ bad: (tried && errors.port) || busyOnPort }" :placeholder="D.port" inputmode="numeric" />
      </div>
    </FormRow>

    <template v-if="isHttps">
      <FormRow :label="D.cert" :tip="D.certTip">
        <!-- 没有证书覆盖时不弹提示框（会让布局跳动），只把下拉文字变黄；按钮和端口框同一列、同宽 -->
        <div class="up">
          <el-select v-model="certSel" class="grow" :class="{ nocover: noCover }" :disabled="!hostOk" :title="noCover ? D.noCover(host) : ''">
            <el-option v-for="o in certOptions" :key="o.value" :label="o.label" :value="o.value" />
          </el-select>
          <span class="colon ghost">:</span>
          <el-dropdown class="getwrap" trigger="click" :disabled="!hostOk" @command="(src: 'acme' | 'self') => openCert([host], src)">
            <button class="btn get" :disabled="!hostOk">{{ D.getCert }}</button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item v-if="!hostIsIP" command="acme">{{ D.applyCert }}</el-dropdown-item>
                <el-dropdown-item command="self">{{ D.selfCert }}</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </FormRow>
      <FormRow :label="D.options" :error="busyOnOptions">
        <div class="opts">
          <span class="og"><label class="opt"><Toggle v-model="f.redirect" :label="D.redirect" /><span class="ot">{{ D.redirect }}</span></label><Tip :text="D.redirectTip" /></span>
          <span class="og"><label class="opt"><Toggle v-model="f.hsts" label="HSTS" /><span class="ot">HSTS</span></label><Tip :text="D.hstsTip" /></span>
          <span class="og"><label class="opt"><Toggle v-model="f.mtls" :label="D.clientAuth" /><span class="ot">{{ D.clientAuth }}</span></label><Tip :text="D.clientAuthTip" /></span>
        </div>
      </FormRow>
    </template>

    <h4 class="sec">{{ D.target }}</h4>
    <FormRow :label="D.kind">
      <div class="seg">
        <span :class="{ on: f.kind === 'proxy' }" @click="f.kind = 'proxy'">{{ T.sites.proxy }}</span>
        <span :class="{ on: f.kind === 'dir' }" @click="f.kind = 'dir'">{{ T.sites.dir }}</span>
      </div>
    </FormRow>
    <FormRow v-if="f.kind === 'proxy'" :label="D.upstream" required :tip="D.upstreamTip" :error="tried ? errors.target : ''">
      <div class="up">
        <el-select v-model="f.upProto" class="upp">
          <el-option label="HTTP" value="http" />
          <el-option label="HTTPS" value="https" />
        </el-select>
        <input v-model="f.upHost" class="inp mono" :class="{ bad: tried && errors.target }" :placeholder="D.upstreamHostPh" spellcheck="false" />
        <span class="colon">:</span>
        <input v-model="f.upPort" class="inp mono upport" :class="{ bad: tried && errors.target }" :placeholder="D.port" inputmode="numeric" />
      </div>
    </FormRow>
    <template v-else>
      <FormRow :label="D.dir" required :tip="D.dirTip" :error="tried ? errors.target : ''">
        <!-- 从 fnOS 的目录选择器里选，选中即授权给应用 -->
        <div class="up">
          <input :value="f.dir" class="inp mono grow pick" :class="{ bad: tried && errors.target }" :placeholder="D.dirPh" readonly @click="chooseDir" />
          <span class="colon ghost">:</span>
          <button class="btn get getwrap" :disabled="picking" @click="chooseDir">{{ D.dirPick }}</button>
        </div>
      </FormRow>
      <FormRow>
        <div class="opts">
          <el-checkbox v-model="f.browse" :label="D.browse" />
          <span class="og"><el-checkbox v-model="f.readme" :label="D.readme" :disabled="!f.browse" /><Tip :text="D.readmeTip" /></span>
        </div>
      </FormRow>
    </template>

    <template #footer>
      <button v-if="isEdit" class="btn ghost-dng" style="margin-right: auto" @click="remove">{{ D.remove }}</button>
      <el-checkbox v-model="f.enabled" :label="D.enabled" class="en" />
      <button class="btn" @click="close">{{ T.common.cancel }}</button>
      <button class="btn pri" :disabled="saving" @click="save">{{ T.common.save }}</button>
    </template>
  </Modal>
</template>

<style scoped>
.opts {
  display: flex;
  align-items: center;
  gap: 28px;
  height: 36px;
}
.og {
  display: inline-flex;
  align-items: center;
}
.og :deep(.tip) {
  vertical-align: 0;
}
/* 文字墨迹比开关、ⓘ 的中心偏上：1 倍屏约 1px，1.25 倍屏约 0.2px（行框取整方式不同）。
   挪 0.5px 折中，各种缩放下偏差都在半个像素以内 */
.ot {
  position: relative;
  top: 0.5px;
}
.opt {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  line-height: 16px;
  font-size: 13px;
  color: var(--text-1);
  white-space: nowrap;
  cursor: pointer;
}
.sec {
  margin: 18px 0 14px;
  font-size: 13px;
  color: var(--text-0);
  font-weight: 600;
  display: flex;
  align-items: center;
  gap: 10px;
}
.sec::after {
  content: '';
  flex: 1;
  height: 1px;
  background: var(--divider);
}
.port {
  width: 100px;
}
.inp:disabled {
  opacity: 0.45;
}
.full {
  width: 100%;
}
.up {
  display: flex;
  align-items: center;
  gap: 8px;
}
.upp {
  width: 100px;
  flex: none;
}
.upport {
  width: 100px;
  flex: none;
}
.colon {
  color: var(--text-3);
}
.grow {
  flex: 1;
  min-width: 0;
}
.get {
  height: 36px;
  width: 100%;
  padding: 0;
  justify-content: center;
}
.getwrap {
  width: 100px;
  flex: none;
}
.ghost {
  visibility: hidden;
}
.pick {
  cursor: pointer;
}
.nocover :deep(.el-select__selected-item) {
  color: var(--warning);
}
.seg {
  display: inline-flex;
  border: 1px solid var(--border);
  border-radius: 6px;
  overflow: hidden;
}
.seg span {
  padding: 0 20px;
  height: 34px;
  line-height: 34px;
  cursor: pointer;
  color: var(--text-1);
  font-size: 13px;
  user-select: none;
}
.seg span.on {
  background: var(--primary);
  color: #fff;
}
.en {
  margin-right: 8px;
}
</style>
