// End-to-end tests against a real Chowkidar and a real Docker. test.sh starts both.
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: 'e2e',
  workers: 1, // the tests follow one another through one new install
  retries: 0,
  timeout: 60_000,
  use: { baseURL: process.env.BASE_URL ?? 'http://localhost:8080', screenshot: 'only-on-failure', trace: 'retain-on-failure' },
  projects: [
    { name: 'setup', testMatch: 'setup.ts' },
    {
      name: 'desktop',
      testMatch: 'journey.spec.ts',
      dependencies: ['setup'],
      use: { viewport: { width: 1440, height: 1000 }, storageState: 'e2e/.state.json' },
    },
    {
      name: 'phone',
      testMatch: 'phone.spec.ts',
      dependencies: ['desktop'],
      use: { ...devices['iPhone 13'], defaultBrowserType: 'chromium', storageState: 'e2e/.state.json' },
    },
  ],
});
