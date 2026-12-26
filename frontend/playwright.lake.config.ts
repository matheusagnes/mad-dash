import { defineConfig } from '@playwright/test';
import base, { lakeSpec } from './playwright.config';

const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18831';
const studioUrl = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:18832';
const lake = process.env.PLAYWRIGHT_LAKE || '/tmp/lake';

// The spec reads PLAYWRIGHT_API_URL itself; workers inherit this process's env.
process.env.PLAYWRIGHT_API_URL = apiUrl;

/**
 * The lake with its engine, which has to be running already: PLAYWRIGHT_LAKE is the folder that
 * it and this user share, and PLAYWRIGHT_LAKE_STOP and PLAYWRIGHT_LAKE_START the commands that
 * stop and start it. See .github/workflows/lake.yml.
 */
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: process.env.TOUR ? '**/lake-tour.spec.ts' : lakeSpec,
  timeout: 90_000,
  outputDir: process.env.TOUR ? 'test-results-tour' : 'test-results',
  workers: 1,
  fullyParallel: false,
  // Each test goes on from where the one before it stopped.
  retries: 0,
  use: { ...base.use, baseURL: studioUrl },
  webServer: [
    {
      command: `bash e2e/backend.sh ${new URL(apiUrl).port} demo MD_LAKE_SOCKET=${lake}/engine.sock MD_LAKE_ROOT=${lake} MD_RUNNER_SOCKET=/tmp/mad-runner/runner.sock`,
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
