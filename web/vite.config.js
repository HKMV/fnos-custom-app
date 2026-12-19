import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import UnoCSS from 'unocss/vite'
import { fileURLToPath, URL } from 'node:url'

// 构建产物直接落到仓库的 app/web（打包脚本 pack.py 会校验它），
// 网关按 <appdest>/web 出盘：/ 出 portal.html，/admin/* 出 admin.html。
export default defineConfig({
  base: '/app/customIcon/',
  plugins: [vue(), UnoCSS()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    outDir: fileURLToPath(new URL('../app/web', import.meta.url)),
    emptyOutDir: true,
    target: 'es2020',
    cssCodeSplit: true,
    rollupOptions: {
      input: {
        portal: fileURLToPath(new URL('./portal.html', import.meta.url)),
        admin: fileURLToPath(new URL('./admin.html', import.meta.url)),
      },
    },
  },
})
