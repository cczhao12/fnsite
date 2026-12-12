<script setup lang="ts">
import { computed, inject, onMounted, ref } from 'vue'
import { api } from '../api'

const data = ref<any>(null)
const err = ref('')
const loading = ref(true)
const toast = inject<(m: string, e?: boolean) => void>('toast')!

onMounted(async () => {
  try {
    data.value = await api.overview()
  } catch (e: any) {
    err.value = e.message
  } finally {
    loading.value = false
  }
})

const coreOK = computed(() => !!data.value?.core_ok)
const pending = computed<string[]>(() => data.value?.pending || [])
const listen = computed<string>(() => (data.value?.listen || []).map((p: number) => ':' + p).join(' '))

function daysText(d: number) {
  if (d === undefined || d === null) return '—'
  if (d < 0) return '已过期'
  return '剩 ' + d + ' 天'
}
function daysClass(d: number) {
  if (d === undefined || d === null) return 'off'
  if (d < 0) return 'err'
  if (d <= 7) return 'err'
  if (d <= 30) return 'warn'
  return 'ok'
}
</script>

<template>
  <div v-if="loading" class="empty">加载中…</div>
  <div v-else-if="err" class="card">
    <p class="muted">读取概览失败：{{ err }}</p>
    <button @click="toast('请检查应用是否在运行')">知道了</button>
  </div>
  <template v-else>
    <div class="grid">
      <div class="card">
        <div class="card-head"><span class="dot" :class="coreOK ? 'ok' : 'err'" /><h2 class="grow">转发服务</h2></div>
        <p class="small">
          <span class="badge" :class="coreOK ? 'ok' : 'err'">{{ coreOK ? '运行中' : '未连接' }}</span>
          <span class="muted mono" style="margin-left: 6px">{{ listen || '未监听端口' }}</span>
        </p>
        <p v-if="data.core_error" class="small" style="color: var(--danger)">{{ data.core_error }}</p>
        <p v-if="data.state_restored" class="small" style="color: var(--warn)">
          状态文件曾损坏，已用最近快照启动
        </p>
      </div>
      <div class="card">
        <div class="card-head"><h2 class="grow">站点</h2></div>
        <p style="font-size: 24px; margin: 0">{{ data.sites.length }}</p>
        <p class="small muted">
          {{ data.sites.filter((s: any) => s.enabled).length }} 个启用 ·
          {{ data.sites.filter((s: any) => !s.cert_ok).length }} 个缺证书
        </p>
      </div>
      <div class="card">
        <div class="card-head"><h2 class="grow">证书</h2></div>
        <p style="font-size: 24px; margin: 0">{{ data.certificates.length }}</p>
        <p class="small muted">
          {{ data.certificates.filter((c: any) => c.status === 'valid').length }} 张有效 ·
          {{ data.certificates.filter((c: any) => c.status === 'error').length }} 张失败
        </p>
      </div>
    </div>

    <div v-if="pending.length" class="card">
      <div class="card-head"><h2 class="grow" style="color: var(--warn)">待处理（{{ pending.length }}）</h2></div>
      <ul style="margin: 0; padding-left: 18px">
        <li v-for="(p, i) in pending" :key="i" class="small">{{ p }}</li>
      </ul>
    </div>

    <div class="card">
      <div class="card-head"><h2 class="grow">站点状态</h2></div>
      <div v-if="!data.sites.length" class="empty">还没有站点。到「站点」页新建一个。</div>
      <table v-else class="tbl-cards">
        <thead>
          <tr><th>域名</th><th>端口</th><th>证书</th><th>有效期</th><th>上游</th></tr>
        </thead>
        <tbody>
          <tr v-for="s in data.sites" :key="s.id">
            <td data-label="域名">
              <span class="dot" :class="s.enabled ? 'ok' : ''" />
              <span class="mono">{{ s.host }}</span>
            </td>
            <td class="num" data-label="端口">{{ s.port }}</td>
            <td data-label="证书">
              <span class="badge" :class="s.cert_ok ? 'ok' : 'err'">{{ s.cert_ok ? s.cert_name : '缺证书' }}</span>
            </td>
            <td class="num" data-label="有效期"><span class="badge" :class="daysClass(s.expires_in)">{{ daysText(s.expires_in) }}</span></td>
            <td class="mono small" data-label="上游">{{ (s.upstreams || []).map((u: any) => u.url).join(', ') }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="card">
      <div class="card-head"><h2 class="grow">证书</h2></div>
      <div v-if="!data.certificates.length" class="empty">还没有证书。到「证书」页申请或导入。</div>
      <table v-else class="tbl-cards">
        <thead><tr><th>名称</th><th>来源</th><th>域名</th><th>剩余</th><th>SAN</th></tr></thead>
        <tbody>
          <tr v-for="c in data.certificates" :key="c.id">
            <td data-label="名称">{{ c.name }}</td>
            <td class="small muted" data-label="来源">{{ c.source }}</td>
            <td class="mono small" data-label="域名">{{ c.names.join(', ') }}</td>
            <td class="num" data-label="剩余"><span class="badge" :class="daysClass(c.days_left)">{{ daysText(c.days_left) }}</span></td>
            <td data-label="SAN">
              <span class="badge" :class="c.san_ok ? 'ok' : 'err'">{{ c.san_ok ? '完整' : '不全' }}</span>
              <span v-if="c.last_error" class="small" style="color: var(--danger)"> {{ c.last_error }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </template>
</template>
