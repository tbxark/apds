import { fileURLToPath, URL } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { loadEnv } from 'vite'
import { defineConfig } from 'vitest/config'

export default defineConfig(({ mode, command, isPreview }) => {
  const target = loadEnv(mode, process.cwd(), 'VITE_').VITE_DEV_API_TARGET || 'http://localhost:8899'
  const proxy = {
    '/auth': { target },
    '/v1': { target },
    '/uploads': { target },
    '/icons': { target },
    '/get/': { target },
    '/udid': { target },
    '/p/': { target },
    '/files/': { target },
  }
  return {
    plugins: [react(), tailwindcss()],
    resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
    define: { __APDS_DEV_PROXY_ORIGIN__: JSON.stringify(command === 'serve' && !isPreview ? new URL(target).origin : '') },
    server: { proxy },
    test: { environment: 'jsdom', setupFiles: ['./src/test/setup.ts'], css: false, restoreMocks: true },
  }
})
