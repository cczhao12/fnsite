import { createApp } from 'vue'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
import 'element-plus/theme-chalk/dark/css-vars.css'
import './styles/theme.css'
import './styles/base.css'
import App from './App.vue'
import { followHostTheme } from './lib/host'

// 在 fnOS 窗口里跟随 fnOS 的亮色/暗色，否则跟随系统设置；先按系统设置显示，避免等宿主应答时闪一下。
const setDark = (dark: boolean) => document.documentElement.classList.toggle('dark', dark)
const media = window.matchMedia('(prefers-color-scheme: dark)')
const followSystem = () => setDark(media.matches)
followSystem()
media.addEventListener('change', followSystem)
followHostTheme(setDark).then((ok) => {
  if (ok) media.removeEventListener('change', followSystem)
})

createApp(App).use(ElementPlus).mount('#app')
