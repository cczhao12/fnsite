<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api } from '../api'
import logo from '../assets/logo.svg'
import AboutLetter from '../components/AboutLetter.vue'
import Icon from '../components/Icon.vue'
import type { IconName } from '../components/icons'
import { T } from '../i18n'
import { REPO_URL, checkUpdate, update } from '../lib/update'
import { errText } from '../store'

const A = T.about
const version = ref('…')
const built = ref('')

onMounted(async () => {
  try {
    const v = await api.version()
    version.value = v.version
    built.value = v.built ? new Date(v.built).toLocaleString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) : ''
  } catch (e) {
    version.value = errText(e)
  }
})

const checkNow = () => checkUpdate(version.value, true)

const links: { label: string; url: string; icon: IconName }[] = [
  { label: A.star, url: REPO_URL, icon: 'star' },
  { label: A.issue, url: `${REPO_URL}/issues`, icon: 'bug' },
  { label: A.changelog, url: `${REPO_URL}/releases`, icon: 'notes' },
]

</script>

<template>
  <section class="page">
    <div class="scroll">
      <div class="center">
        <div class="sheet">
          <div class="profile">
            <div class="id">
              <img class="logo" :src="logo" alt="" />
              <div class="nm">{{ T.app.name }}</div>
              <div class="en">Site Station</div>

              <div class="meta">
                <div class="vline mono">{{ A.version(version) }}</div>
                <div v-if="built" class="built">{{ A.built(built) }}</div>
              </div>

              <!-- 只有一行，结果变化时高度不变 -->
              <div v-if="!update.store" class="chk">
                <span v-if="update.check.s === 'checking'" class="st">{{ A.checking }}</span>
                <template v-else>
                  <button v-if="update.check.s === 'new'" class="badge" @click="update.dialog = true">{{ A.newVersion(update.check.pending[0].version) }}</button>
                  <span v-else-if="update.check.s === 'latest'" class="st ok"><Icon name="check" />{{ A.upToDate }}</span>
                  <span v-else-if="update.check.s === 'failed'" class="st err" :title="update.check.err">{{ A.checkFailed }}</span>
                  <button class="btn sm" @click="checkNow">{{ A.checkUpdate }}</button>
                </template>
              </div>
            </div>

            <nav class="links">
              <a v-for="l in links" :key="l.label" class="lk" :href="l.url" target="_blank" rel="noopener">
                <Icon :name="l.icon" /><span>{{ l.label }}</span><Icon name="external" class="ext" />
              </a>
            </nav>
          </div>

          <div class="body">
            <AboutLetter />
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
/* 内容不满一屏时在页面里垂直居中，超出时正常滚动。
   尺寸按 fnOS 默认窗口（1100×640，内容区约 864×588）适配：默认窗口里不出滚动条。 */
.center {
  min-height: 100%;
  display: flex;
  align-items: center;
  /* 页面容器底部有 28px 内边距，上面留 20px，看起来上下对称 */
  padding: 20px 0 0;
  box-sizing: border-box;
}
.sheet {
  flex: 1;
  max-width: 1000px;
  margin: 0 auto;
  display: grid;
  grid-template-columns: 220px 1fr;
}

.profile {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 20px;
  padding: 4px 28px 0 4px;
  border-right: 1px solid var(--divider);
  text-align: center;
}
.logo {
  display: block;
  width: 80px;
  height: 80px;
  margin: 0 auto;
  border-radius: 19px; /* 和图标本身的圆角一致，阴影才贴合 */
  box-shadow: 0 10px 24px rgba(0, 102, 255, 0.28);
}
.nm {
  margin-top: 18px;
  font-size: 20px;
  font-weight: 600;
  color: var(--text-0);
}
.en {
  margin-top: 2px;
  font-size: 12px;
  letter-spacing: 1px;
  color: var(--text-3);
}
.meta {
  margin: 20px auto 0;
  padding-top: 16px;
  width: 140px;
  border-top: 1px solid var(--divider);
}
.vline {
  font-size: 13px;
  color: var(--text-1);
}
.built {
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-3);
}
.chk {
  margin-top: 14px;
  min-height: 26px;
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  align-items: center;
  gap: 10px;
}
.st {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: var(--text-3);
}
.st.ok {
  color: var(--success);
}
.st.err {
  color: var(--danger);
}
.st :deep(.icon) {
  width: 12px;
  height: 12px;
}
.badge {
  border: 0;
  padding: 2px 10px;
  border-radius: 10px;
  background: var(--primary-bg);
  color: var(--primary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
}
.badge:hover {
  background: var(--primary);
  color: #fff;
}
.links {
  display: flex;
  flex-direction: column;
  text-align: left;
}
.lk {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 36px;
  padding: 0 10px;
  border-radius: 8px;
  font-size: 13px;
  color: var(--text-1);
  text-decoration: none;
}
.lk span {
  flex: 1;
}
.lk :deep(.icon) {
  width: 14px;
  height: 14px;
  color: var(--text-3);
}
.lk .ext {
  width: 12px;
  height: 12px;
  opacity: 0;
}
.lk:hover {
  background: var(--hover);
  color: var(--primary);
}
.lk:hover :deep(.icon) {
  color: var(--primary);
}
.lk:hover .ext {
  opacity: 1;
}

.body {
  min-width: 0;
  padding: 4px 4px 0 36px;
}
@media (max-width: 760px) {
  .sheet {
    grid-template-columns: 1fr;
  }
  .profile {
    padding: 0 0 24px;
    border-right: 0;
    border-bottom: 1px solid var(--divider);
  }
  .body {
    padding: 24px 0 0;
  }
}
</style>
