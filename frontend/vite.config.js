import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// The optional dev server proxies API calls to the desktop app's local HTTP
// service. Override the target with SIGXOROPERATIONS_DEV_URL (the port is saved in
// <data_dir>/listen_port).
const backend = process.env.SIGXOROPERATIONS_DEV_URL || 'http://127.0.0.1:8095'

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
