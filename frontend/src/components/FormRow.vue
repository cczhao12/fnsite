<script setup lang="ts">
// 行式表单：标签在左，输入在右；说明收进 ⓘ，错误显示在输入下方。
// 手机布局里标签在上（加粗），说明直接显示在输入下方（触屏没有悬停）；extra 放在标签右边（例如“获取证书”）。
import { mobile } from '../lib/mobile'
import Tip from './Tip.vue'

defineProps<{ label?: string; required?: boolean; tip?: string; error?: string; top?: boolean }>()
</script>

<template>
  <div class="fr" :class="{ top, nolabel: !label && !$slots.extra }">
    <div class="fl">
      <span v-if="label" class="lt" :title="label">{{ label }}</span>
      <i v-if="required" class="req">*</i>
      <Tip v-if="tip && !mobile" :text="tip" />
      <span v-if="$slots.extra" class="ex"><slot name="extra" /></span>
    </div>
    <div class="fc">
      <slot />
      <div v-if="error" class="err" :title="error">{{ error }}</div>
      <div v-if="tip && mobile" class="mhelp">{{ tip }}</div>
    </div>
  </div>
</template>

<style scoped>
.fr {
  display: flex;
  align-items: center;
  gap: 16px;
  min-height: 36px;
  margin-bottom: 18px;
}
.fr.top {
  align-items: flex-start;
}
.fr.top .fl {
  padding-top: 8px;
}
/* 标签列宽度由弹窗按自己最长的标签设置（--fl-w），默认按站点弹窗这种短标签 */
.fl {
  width: var(--fl-w, 64px);
  flex: none;
  font-size: 13px;
  color: var(--text-1);
  display: flex;
  align-items: center;
}
/* 标签不换行，过长时省略，悬停看全文 */
.lt {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}
.req {
  color: var(--danger);
  font-style: normal;
  margin-left: 2px;
}
.ex {
  margin-left: auto;
}
.fc {
  flex: 1;
  min-width: 0;
  position: relative;
}
/* 错误不占位置：显示在行间的空隙里，出现和消失都不会让下面的内容跳动 */
.fc > .err {
  position: absolute;
  left: 0;
  right: 0;
  top: 100%;
  margin-top: 1px;
  font-size: 12px;
  line-height: 16px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* —— 手机 —— */
html.m .fr {
  display: block;
  margin-bottom: 20px;
}
html.m .fl {
  width: auto;
  font-size: 15px;
  font-weight: 600;
  color: var(--text-0);
  margin-bottom: 10px;
  padding-top: 0;
}
html.m .fr.nolabel .fl {
  display: none;
}
html.m .ex {
  font-weight: 400;
  font-size: 14px;
}
html.m .fc > .err {
  position: static;
  margin-top: 6px;
  font-size: 13px;
  line-height: 1.5;
  white-space: normal;
}
.mhelp {
  margin-top: 8px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--text-3);
}
</style>
