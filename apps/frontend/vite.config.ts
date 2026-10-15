import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    // In local dev, the Go API runs on :8080 (see README).
    proxy: { '/api': process.env.ATLAS_API_URL ?? 'http://localhost:8080' },
  },
  worker: { format: 'es' },
  build: {
    // MapLibre's main thread code alone is ~1.1 MB minified; anything above that deserves a look.
    chunkSizeWarningLimit: 1400,
  },
  test: {
    include: ['src/**/*.test.ts'],
  },
})
