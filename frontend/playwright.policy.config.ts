import { fileURLToPath } from 'node:url';
import { defineConfig } from '@playwright/test';
import base, { policySpec } from './playwright.config';

const port = 18825;
const studioUrl = `http://127.0.0.1:${port}`;

process.env.PLAYWRIGHT_API_URL = studioUrl;

/**
 * The built pages, given by the server with their content policy (`npm run test:e2e:policy`).
 * Vite gives them without it, so the other suites would not notice a page that breaks it.
 */
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: policySpec,
  timeout: 90_000,
  workers: 1,
  fullyParallel: false,
  use: {
    ...base.use,
    baseURL: studioUrl,
    // The sites of the tests are made up, so to Chrome they are on the internet, and it lets no
    // site there open a page of this machine before a person agrees.
    launchOptions: { args: ['--disable-features=LocalNetworkAccessChecks'] },
  },
  webServer: {
    // The same server is another site by its other name.
    command: `npx vite build && bash e2e/backend.sh ${port} demo MD_STUDIO_URL=${studioUrl} MD_EMBED_ALLOWED_ORIGINS=http://localhost:${port}`,
    env: { STUDIO_FILES: fileURLToPath(new URL('./dist', import.meta.url)) },
    url: `${studioUrl}/api/v1/health`,
    reuseExistingServer: false,
    gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
    timeout: 240_000,
  },
});
