import { defineConfig, devices } from '@playwright/test'

export default defineConfig({
  testDir: '.',
  reporter: 'list',
  // The test waits for a whole campaign to be sent, on slow machines as well.
  timeout: 90_000,
  use: {
    ...devices['Desktop Chrome'],
    baseURL: process.env.BASE_URL,
    locale: 'tr-TR',
    testIdAttribute: 'data-test',
  },
})
