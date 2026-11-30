import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// base 用相对路径：页面挂在统一网关的 /app/sitestation/ 下，不写死前缀。
export default defineConfig({
  base: './',
  plugins: [vue()],
})
