import { defineConfig } from '@playwright/test'
import { browser } from './base'

/**
 * The web app with a real hub, real agents and real containers in the lab: npm run e2e:hub
 * Start the lab first with backend/build.sh and "backend/lab/lab.sh up". The tests use a
 * database of their own; "lab.sh stack" brings back what was there before.
 */
export default defineConfig({
  testMatch: 'hub/*.spec.ts',
  outputDir: 'results/hub',
  forbidOnly: !!process.env.CI,
  workers: 1,
  timeout: 60_000,
  expect: { timeout: 15_000 },
  reporter: [['list']],
  use: {
    ...browser, baseURL: 'http://127.0.0.1:5174', locale: 'en-US', viewport: { width: 1440, height: 900 },
    actionTimeout: 10_000, screenshot: 'only-on-failure', trace: 'off', // a trace would hold the session cookie
  },
  webServer: {
    command: 'npm run dev', cwd: '..', url: 'http://127.0.0.1:5174', reuseExistingServer: !process.env.CI,
    env: { MYVM_HUB: 'http://127.0.0.1:18080' },
  },
})
