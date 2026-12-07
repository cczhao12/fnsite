<script setup lang="ts">
// 图标统一用开源图标库 Lucide（ISC 许可，见 NOTICE），按名字取；只打包用到的图标。
import {
  ArrowRight,
  Ban,
  Bug,
  Check,
  ChevronDown,
  ChevronRight,
  CircleQuestionMark,
  CirclePause,
  CirclePlay,
  Code,
  Download,
  Ellipsis,
  ExternalLink,
  Eye,
  EyeOff,
  Folder,
  FolderCode,
  Globe,
  Info,
  KeyRound,
  LayoutGrid,
  Lock,
  NotebookText,
  Pencil,
  Plus,
  RefreshCw,
  ScrollText,
  Server,
  Settings,
  ShieldCheck,
  SquareArrowUpRight,
  Star,
  Trash,
  X,
} from '@lucide/vue'
import type { Component } from 'vue'
import type { IconName } from './icons'

defineProps<{ name: IconName }>()

const icons: Record<IconName, Component> = {
  home: LayoutGrid,
  site: Globe,
  cert: Lock,
  settings: Settings,
  log: ScrollText,
  info: Info,
  proxy: Server, // 反向代理
  static: FolderCode, // 静态目录
  folder: Folder, // 普通文件夹（证书的应用文件目录等）
  plus: Plus,
  open: SquareArrowUpRight,
  close: X,
  check: Check,
  code: Code,
  help: CircleQuestionMark,
  bug: Bug,
  notes: NotebookText,
  star: Star,
  license: ShieldCheck,
  external: ExternalLink,
  eye: Eye,
  eyeOff: EyeOff,
  chevron: ChevronDown,
  more: Ellipsis,
  edit: Pencil,
  trash: Trash,
  pause: CirclePause,
  play: CirclePlay,
  refresh: RefreshCw,
  download: Download,
  right: ChevronRight,
  ban: Ban,
  key: KeyRound,
  arrow: ArrowRight,
}
</script>

<template>
  <component :is="icons[name]" class="icon" :size="16" :stroke-width="1.75" aria-hidden="true" />
</template>

<style scoped>
.icon {
  width: 16px;
  height: 16px;
  flex: none;
}
</style>
