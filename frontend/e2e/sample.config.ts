import { defineConfig } from '@playwright/test'
import { browser } from './base'

/** The web app with sample data. It needs no server: npm run e2e */
export default defineConfig({
  testMatch: 'sample/*.spec.ts',
  outputDir: 'results/sample',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  workers: 3,
  timeout: 20_000,
  expect: { timeout: 5_000 },
  reporter: [['line']],
  use: {
    ...browser, baseURL: 'http://127.0.0.1:5173', locale: 'en-US', viewport: { width: 1440, height: 900 },
    actionTimeout: 5_000, screenshot: 'only-on-failure', trace: 'retain-on-failure',
  },
  webServer: { command: 'npm run preview:demo', cwd: '..', url: 'http://127.0.0.1:5173', reuseExistingServer: !process.env.CI },
})
