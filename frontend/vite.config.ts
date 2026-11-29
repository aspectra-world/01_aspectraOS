import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

const backend = process.env.ASPECTRA_BACKEND ?? 'http://localhost:8080'

// `vite build --mode demo` produces the design preview: one JS chunk, relative paths,
// mock backend (src/demo). scripts/inline-preview.mjs then folds it into a single HTML file.
export default defineConfig(({ mode }) => ({
  plugins: [react(), tailwindcss()],
  base: mode === 'demo' ? './' : '/',
  server: {
    port: 5173,
    proxy: {
      '/api/ws': { target: backend.replace('http', 'ws'), ws: true },
      '/api': { target: backend, changeOrigin: false },
    },
  },
  build: {
    outDir: mode === 'demo' ? 'dist-preview' : 'dist',
    chunkSizeWarningLimit: mode === 'demo' ? 4000 : 900,
    assetsInlineLimit: mode === 'demo' ? 100_000_000 : undefined,
    rollupOptions: mode === 'demo' ? { output: { codeSplitting: false } } : undefined,
  },
}))
