import { defineConfig } from '@playwright/test';
import base from './playwright.config';

const external = process.env.PLAYWRIGHT_DEMO_EXTERNAL_SERVER === '1';
const apiUrl = 'http://127.0.0.1:18815';
const studioUrl = 'http://127.0.0.1:18816';

/**
 * The public demonstration (`npm run test:e2e:demo`), which has no accounts and nothing
 * seeded. It starts its own server and Vite, unless it is told to visit one that is running.
 */
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: '**/demo-sessions.spec.ts',
  workers: 1,
  use: { ...base.use, baseURL: external ? process.env.PLAYWRIGHT_BASE_URL : studioUrl },
  webServer: external
    ? undefined
    : [
        {
          command: `bash e2e/backend.sh ${new URL(apiUrl).port} - MD_DEMO_MODE=true`,
          url: `${apiUrl}/api/v1/health`,
          reuseExistingServer: false,
          gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
          timeout: 180_000,
        },
        {
          command: `npm run dev -- --host 127.0.0.1 --port ${new URL(studioUrl).port} --strictPort`,
          url: studioUrl,
          env: { MD_API_PROXY_TARGET: apiUrl },
          reuseExistingServer: false,
          timeout: 60_000,
        },
      ],
});
