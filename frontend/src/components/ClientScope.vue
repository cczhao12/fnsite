<script setup lang="ts">
// 客户端证书能访问哪些站点：不选 = 所有开启了 mTLS 的站点；选了就只能访问选中的。
// 只占一行（选中多个时折叠成“第一个 +N”），弹窗高度不随选择变化。
import { computed } from 'vue'
import { T } from '../i18n'
import { mobile } from '../lib/mobile'
import { siteAddr } from '../lib/view'
import PickSelect from './PickSelect.vue'
import { data } from '../store'

const model = defineModel<string[]>({ required: true })
const CL = T.clients
const mtlsSites = computed(() => data.sites.filter((s) => s.proto === 'https' && s.mtls))
</script>

<template>
  <PickSelect
    v-if="mobile"
    v-model="model as string[]"
    multiple
    :all-label="CL.mAll"
    :options="mtlsSites.map((s) => ({ value: s.id, label: s.name || siteAddr(s), sub: s.name ? siteAddr(s) : undefined }))"
    :title="CL.scope"
  />
  <el-select v-else v-model="model" multiple collapse-tags collapse-tags-tooltip :max-collapse-tags="1" clearable :placeholder="CL.scopeAll" style="width: 100%">
    <el-option v-for="s in mtlsSites" :key="s.id" :label="s.name || siteAddr(s)" :value="s.id">
      <span>{{ s.name || siteAddr(s) }}</span>
      <span v-if="s.name" class="addr">{{ siteAddr(s) }}</span>
    </el-option>
  </el-select>
</template>

<style scoped>
.addr {
  margin-left: 8px;
  color: var(--text-3);
  font-size: 12px;
}
</style>
