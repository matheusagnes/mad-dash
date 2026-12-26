import { defineConfig } from '@playwright/test';
import base, { assistantSpec } from './playwright.config';

const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18811';
const studioUrl = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:18812';
const modelUrl = process.env.PLAYWRIGHT_MODEL_URL || 'http://127.0.0.1:18813';

// The spec reads PLAYWRIGHT_API_URL itself; workers inherit this process's env.
process.env.PLAYWRIGHT_API_URL = apiUrl;

/**
 * The chat of the studio with a language model that is a script in this machine
 * (`npm run test:e2e:assistant`). It starts everything: the model, the Go server alone with
 * a database of its own, and Vite.
 */
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: assistantSpec,
  timeout: 60_000,
  workers: 1,
  fullyParallel: false,
  // Less than a test has, so that a failure says which step it was.
  use: { ...base.use, baseURL: studioUrl, actionTimeout: 10_000 },
  webServer: [
    {
      command: `node e2e/fake-model.mjs ${new URL(modelUrl).port}`,
      url: modelUrl,
      reuseExistingServer: false,
    },
    {
      command: `bash e2e/backend.sh ${new URL(apiUrl).port} demo OPENROUTER_URL=${modelUrl}`,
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
