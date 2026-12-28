import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vite'

const file = (path: string) => fileURLToPath(new URL(path, import.meta.url))

// The mode "demo" replaces the hub with sample data. Only then is that data part of the build.
export default defineConfig(({ mode }) => ({
  plugins: [vue()],
  resolve: { alias: { '@': file('./src'), '#api': file(mode === 'demo' ? './src/api/demo.ts' : './src/api/http.ts') } },
  server: {
    host: '127.0.0.1',
    port: mode === 'demo' ? 5173 : 5174,
    strictPort: true,
    proxy: mode === 'demo' ? undefined : { '/api': process.env.MYVM_HUB ?? 'http://127.0.0.1:8080' },
  },
}))
