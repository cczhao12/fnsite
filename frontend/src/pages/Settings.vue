<script setup lang="ts">
import { ElMessage } from 'element-plus'
import { computed, reactive, ref, watch } from 'vue'
import { api } from '../api'
import { T } from '../i18n'
import { isIP } from '../lib/validate'
import { data, run } from '../store'

const S = T.settings
const defaults = { http: '80', https: '443', resolvers: '223.5.5.5, 119.29.29.29, 1.1.1.1, 8.8.8.8', email: '' }
const f = reactive({ ...defaults })
const tried = ref(false)
const saving = ref(false)

watch(
  () => data.settings,
  (s) => {
    if (!s) return
    Object.assign(f, { http: String(s.default_http_port), https: String(s.default_https_port), resolvers: s.resolvers.join(', '), email: s.acme_email })
  },
  { immediate: true },
)

const resolvers = computed(() => f.resolvers.split(/[\s,，]+/).map((x) => x.trim()).filter(Boolean))
const badPort = (v: string) => !/^\d+$/.test(v) || Number(v) < 1 || Number(v) > 65535
const errors = computed(() => ({
  http: badPort(f.http) ? S.errPort : '',
  https: badPort(f.https) ? S.errPort : '',
  // 每项是 IP 或 IP:端口
  resolvers: !resolvers.value.length || resolvers.value.some((r) => !isIP(r.replace(/:\d+$/, ''))) ? S.errResolvers : '',
  email: f.email.trim() && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(f.email.trim()) ? S.errEmail : '',
}))

const dirty = computed(() => {
  const s = data.settings
  if (!s) return false
  return (
    f.http !== String(s.default_http_port) ||
    f.https !== String(s.default_https_port) ||
    resolvers.value.join(',') !== s.resolvers.join(',') ||
    f.email.trim() !== s.acme_email
  )
})

async function save() {
  tried.value = true
  if (Object.values(errors.value).some(Boolean)) return
  saving.value = true
  await run(async () => {
    data.settings = await api.saveSettings({
      default_http_port: Number(f.http),
      default_https_port: Number(f.https),
      resolvers: resolvers.value,
      acme_email: f.email.trim(),
    })
  }, T.common.saved)
  saving.value = false
}

function reset() {
  Object.assign(f, defaults)
  ElMessage.info(S.resetDone)
}
</script>

<template>
  <section class="page">
    <div class="scroll" style="padding-top: 20px">
      <h3 class="gt">{{ S.groupPorts }}</h3>
      <div class="card">
        <div class="row">
          <div class="lt">
            <b>{{ S.httpPort }}</b>
            <span>{{ S.httpPortHelp }}</span>
          </div>
          <div class="rt">
            <input v-model="f.http" class="inp mono port" :class="{ bad: tried && errors.http }" inputmode="numeric" />
            <div v-if="tried && errors.http" class="err">{{ errors.http }}</div>
          </div>
        </div>
        <div class="row">
          <div class="lt">
            <b>{{ S.httpsPort }}</b>
            <span>{{ S.httpsPortHelp }}</span>
          </div>
          <div class="rt">
            <input v-model="f.https" class="inp mono port" :class="{ bad: tried && errors.https }" inputmode="numeric" />
            <div v-if="tried && errors.https" class="err">{{ errors.https }}</div>
          </div>
        </div>
      </div>

      <h3 class="gt">{{ S.groupAcme }}</h3>
      <div class="card">
        <div class="row">
          <div class="lt">
            <b>{{ S.resolvers }}</b>
            <span>{{ S.resolversHelp }}</span>
          </div>
          <div class="rt">
            <input v-model="f.resolvers" class="inp mono wide" :class="{ bad: tried && errors.resolvers }" spellcheck="false" />
            <div v-if="tried && errors.resolvers" class="err">{{ errors.resolvers }}</div>
          </div>
        </div>
        <div class="row">
          <div class="lt">
            <b>{{ S.email }}</b>
            <span>{{ S.emailHelp }}</span>
          </div>
          <div class="rt">
            <input v-model="f.email" class="inp wide" :class="{ bad: tried && errors.email }" :placeholder="S.emailPh" />
            <div v-if="tried && errors.email" class="err">{{ errors.email }}</div>
          </div>
        </div>
      </div>

      <div class="acts">
        <button class="btn" @click="reset">{{ S.reset }}</button>
        <button class="btn pri" :disabled="saving || !dirty" @click="save">{{ T.common.save }}</button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.gt {
  margin: 0 0 12px;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-0);
}
.gt:not(:first-child) {
  margin-top: 24px;
}
.card {
  padding: 4px 22px;
}
.row {
  display: flex;
  align-items: flex-start;
  gap: 32px;
  padding: 18px 0;
}
.row + .row {
  border-top: 1px solid var(--divider);
}
.lt {
  flex: 1;
  min-width: 0;
}
.lt b {
  display: block;
  font-weight: 500;
  font-size: 14px;
  color: var(--text-0);
  margin-bottom: 4px;
}
.lt span {
  font-size: 12px;
  color: var(--text-2);
  line-height: 1.7;
}
.rt {
  flex: none;
  width: 360px;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  position: relative;
}
/* 错误不占位置，出现时不让布局跳动 */
.rt .err {
  position: absolute;
  top: 100%;
  right: 0;
  margin-top: 2px;
  font-size: 12px;
  line-height: 16px;
  white-space: nowrap;
}
.port {
  width: 140px;
}
.wide {
  width: 360px;
}
.acts {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 20px;
}
</style>
