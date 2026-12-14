import { defineConfig } from '@playwright/test';
import { nextBackend } from './e2e/backend-env';

// Deterministic browser regressions: every API/model response is intercepted.
export default defineConfig({
  testDir: './e2e',
  testMatch: [
    'ssr.spec.ts',
    'ux.spec.ts',
    'access.spec.ts',
    'analysis.spec.ts',
    'analysis-live.spec.ts',
    'external-proposals.spec.ts',
    'gitlab.spec.ts',
    'classification.spec.ts',
    'rag.spec.ts',
    'summaries.spec.ts',
    'glossary.spec.ts',
    'chat-model-limits.spec.ts',
    'test-cases.spec.ts',
    'test-case-impact.spec.ts',
  ],
  timeout: 30000,
  workers: 1,
  use: {
    baseURL: 'http://127.0.0.1:3101',
    launchOptions: {
      args: ['--no-sandbox'],
      ...(process.env.E2E_CHROMIUM_PATH ? { executablePath: process.env.E2E_CHROMIUM_PATH } : {}),
    },
  },
  projects: [
    { name: 'desktop', use: { viewport: { width: 1920, height: 1080 } } },
    {
      name: 'narrow',
      testMatch: [
        'ux.spec.ts',
        'access.spec.ts',
        'external-proposals.spec.ts',
        'gitlab.spec.ts',
        'chat-model-limits.spec.ts',
        'test-cases.spec.ts',
        'test-case-impact.spec.ts',
      ],
      use: { viewport: { width: 390, height: 844 } },
    },
  ],
  webServer: {
    env: nextBackend,
    command: 'bun run start -- -p 3101',
    url: 'http://127.0.0.1:3101/favicon.ico',
    reuseExistingServer: false,
    timeout: 120000,
  },
});
