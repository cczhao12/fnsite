import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// base: './' 让资源用相对路径，应用被网关挂在 /app/fnsite/ 下也能正确加载
export default defineConfig({
  plugins: [vue()],
  base: './',
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 900,
  },
  server: {
    proxy: {
      '/api': { target: 'http://127.0.0.1:8787', changeOrigin: true },
    },
  },
})
