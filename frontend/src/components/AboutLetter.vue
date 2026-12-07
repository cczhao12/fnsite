<script setup lang="ts">
// 关于里的信和赞赏码：桌面在关于页右侧，手机在“设置 › 关于”的面板里。
import { T } from '../i18n'

const A = T.about
// 赞赏码放在 src/assets/sponsor/wechat.png，没有图时不显示（本地开发显示占位框）。只用微信赞赏码：赞赏时可以留言区分软件。
const qrFiles = import.meta.glob('../assets/sponsor/*.{png,jpg,jpeg,webp}', { eager: true, import: 'default' }) as Record<string, string>
const qrs = [{ key: 'wechat', label: A.wechat, dot: '#07c160' }]
  .map((q) => ({ ...q, src: Object.entries(qrFiles).find(([p]) => p.split('/').pop()!.startsWith(q.key + '.'))?.[1] }))
  .filter((q) => q.src || import.meta.env.DEV)
</script>

<template>
  <div class="al">
    <article class="letter">
      <h2>{{ A.hello }}</h2>
      <p v-for="(p, i) in A.letter" :key="i">{{ p }}</p>
      <p class="sign">{{ A.sign }}</p>
    </article>

    <div v-if="qrs.length" class="pay">
      <figure v-for="q in qrs" :key="q.key" class="qr">
        <img v-if="q.src" :src="q.src" :alt="q.label" />
        <div v-else class="ph">{{ A.qrPending }}</div>
        <figcaption><i :style="{ background: q.dot }" />{{ q.label }}</figcaption>
      </figure>
      <div class="note">
        <p v-for="(n, i) in A.qrNote" :key="i">{{ n }}</p>
      </div>
    </div>
  </div>
</template>

<style scoped>
.al {
  --serif: 'Noto Serif SC', 'Source Han Serif SC', 'Source Han Serif CN', 'Songti SC', 'STSong', serif;
}
.letter {
  font-family: var(--serif);
}
.letter h2 {
  margin: 0 0 12px;
  font-size: 22px;
  font-weight: 600;
  letter-spacing: 1px;
  color: var(--text-0);
}
.letter p {
  margin: 0 0 8px;
  font-size: 14px;
  line-height: 1.8;
  color: var(--text-1);
  text-align: justify;
}
.letter .sign {
  margin-top: 4px;
  text-align: right;
  color: var(--text-2);
}
.pay {
  margin-top: 14px;
  padding-top: 14px;
  border-top: 1px dashed var(--border);
  display: flex;
  align-items: center;
  gap: 20px;
}
.qr {
  margin: 0;
  text-align: center;
}
.qr img,
.ph {
  width: 108px;
  height: 108px;
  border-radius: 12px;
  display: block;
}
.qr img {
  object-fit: contain;
  background: #fff;
  padding: 6px;
  box-sizing: border-box;
}
.ph {
  border: 1px dashed var(--border);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--text-3);
}
.qr figcaption {
  margin-top: 8px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  color: var(--text-1);
}
.qr figcaption i {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}
.note {
  flex: 1;
  min-width: 0;
  padding-left: 4px;
}
.note p {
  margin: 0;
  font-size: 13px;
  line-height: 1.9;
  color: var(--text-2);
}


html.m .letter p {
  font-size: 15px;
}
html.m .pay {
  gap: 14px;
}
html.m .note {
  padding: 0;
}
</style>
