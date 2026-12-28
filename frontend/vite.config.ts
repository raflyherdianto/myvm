import { readFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vite'

const file = (path: string) => fileURLToPath(new URL(path, import.meta.url))

/** The browser tests run under the same security policy as the real web server. */
const policy = readFileSync(file('./nginx/headers.conf'), 'utf8').match(/Content-Security-Policy "([^"]+)"/)![1]

// The mode "demo" replaces the hub with sample data. Only then is that data part of the build.
export default defineConfig(({ mode }) => ({
  plugins: [vue()],
  resolve: { alias: { '@': file('./src'), '#api': file(mode === 'demo' ? './src/api/demo.ts' : './src/api/http.ts') } },
  preview: { host: '127.0.0.1', port: 5173, strictPort: true, headers: { 'Content-Security-Policy': policy } },
  server: {
    host: '127.0.0.1',
    port: mode === 'demo' ? 5173 : 5174,
    strictPort: true,
    proxy: mode === 'demo' ? undefined : { '/api': { target: process.env.MYVM_HUB ?? 'http://127.0.0.1:8080', ws: true } },
  },
}))
