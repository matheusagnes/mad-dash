import { defineConfig } from '@playwright/test';
import { metricsToken } from './e2e/instance';
import base, { isolatedSpecs } from './playwright.config';

const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
const studioUrl = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:18774';

// The specs read PLAYWRIGHT_API_URL themselves; workers inherit this process's env.
process.env.PLAYWRIGHT_API_URL = apiUrl;

// A browser gives no passkey to a page at an IP address.
const namedStudio = `http://localhost:${new URL(studioUrl).port}`;
process.env.NAMED_STUDIO_URL = namedStudio;

/**
 * Specs that need the fictional monitoring organizations instead of the demo
 * seed (`npm run test:e2e:isolated`). Starts its own disposable backend and its
 * own Vite server, so nothing has to be running and no local data is touched.
 *
 * One worker: these specs share one fixture and change its permissions.
 */
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: isolatedSpecs,
  timeout: 120_000,
  workers: 1,
  fullyParallel: false,
  use: { ...base.use, baseURL: studioUrl, locale: 'pt-BR' },
  webServer: [
    {
      command: `bash e2e/backend.sh ${new URL(apiUrl).port} monitoring MD_METRICS_ENABLED=true MD_METRICS_TOKEN=${metricsToken} MD_METRICS_QUEUES=default,reports MD_RECOVERY_STATUS_FILE=recovery.json MD_STUDIO_URL=${namedStudio}`,
      url: `${apiUrl}/api/v1/health`,
      reuseExistingServer: false,
      gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
      timeout: 120_000,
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
