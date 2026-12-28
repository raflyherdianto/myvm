import { defineConfig } from '@playwright/test'
import { browser } from './base'

/**
 * The real images and Compose files, installed on two empty pretend VMs the way the README
 * says: npm run e2e:install. First run lab.sh down, lab.sh up and install.sh in backend/lab.
 */
export default defineConfig({
  testMatch: 'install/*.spec.ts',
  outputDir: 'results/install',
  workers: 1,
  timeout: 120_000,
  expect: { timeout: 20_000 },
  reporter: [['list']],
  use: {
    ...browser, baseURL: 'http://127.0.0.1:18080', locale: 'en-US', viewport: { width: 1440, height: 900 },
    actionTimeout: 10_000, screenshot: 'only-on-failure', trace: 'off',
  },
})
