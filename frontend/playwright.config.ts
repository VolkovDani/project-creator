import { defineConfig } from '@playwright/test';
import { nextBackend } from './e2e/backend-env';

if (!process.env.E2E_DATABASE_URL)
  throw new Error('E2E_DATABASE_URL must point to a disposable PostgreSQL database');
export default defineConfig({
  metadata: { liveBackend: true },
  testDir: './e2e',
  testIgnore: [
    'ux.spec.ts',
    'access.spec.ts',
    'external-proposals.spec.ts',
    'gitlab.spec.ts',
    'chat-model-limits.spec.ts',
    'test-cases.spec.ts',
    'test-case-impact.spec.ts',
  ],
  timeout: 30000,
  fullyParallel: false,
  workers: 1,
  use: {
    baseURL: 'http://127.0.0.1:3100',
    launchOptions: process.env.E2E_CHROMIUM_PATH
      ? { executablePath: process.env.E2E_CHROMIUM_PATH, args: ['--no-sandbox'] }
      : {},
  },
  webServer: [
    {
      command: 'go run ../cmd/server',
      url: 'http://127.0.0.1:8080/graphql',
      env: {
        PROJECT_CREATOR_TOKEN: nextBackend.PROJECT_CREATOR_TOKEN,
        PROJECT_CREATOR_DATABASE_URL: process.env.E2E_DATABASE_URL,
        PROJECT_CREATOR_ANALYSIS_DEFAULT_THRESHOLD: '0.735',
        ANALYSIS_HISTORY_RETENTION_DAYS: '2',
      },
      reuseExistingServer: false,
      timeout: 120000,
    },
    {
      command: 'bun run start -- -p 3100',
      url: 'http://127.0.0.1:3100/favicon.ico',
      env: nextBackend,
      reuseExistingServer: false,
      timeout: 120000,
    },
  ],
});
