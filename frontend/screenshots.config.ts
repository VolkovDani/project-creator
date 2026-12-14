import { defineConfig } from '@playwright/test';
import { nextBackend } from './e2e/backend-env';
export default defineConfig({
  testDir: './e2e',
  testMatch: 'screenshots.spec.ts',
  workers: 1,
  use: {
    baseURL: 'http://127.0.0.1:3101',
    viewport: { width: 1920, height: 1080 },
    launchOptions: { args: ['--no-sandbox'] },
  },
  webServer: {
    env: nextBackend,
    command: 'bun run start -- -p 3101',
    url: 'http://127.0.0.1:3101/favicon.ico',
    reuseExistingServer: false,
    timeout: 120000,
  },
});
