import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// The dev server proxies API calls to a running databak instance. Override the
// target with DATABAK_DEV_URL when the backend listens elsewhere.
const backend = process.env.DATABAK_DEV_URL || 'http://127.0.0.1:8095'

export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    proxy: {
      // Keep the browser Host so the terminal's same-origin WebSocket check
      // still matches when the dev proxy forwards the upgrade request.
      '/api': { target: backend, ws: true },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 1600,
  },
})
