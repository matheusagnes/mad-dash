import { defineConfig, devices } from '@playwright/test';

const studioUrl = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:7410';
const studioPort = Number(new URL(studioUrl).port) || 7410;

/** Specs that need the monitoring fixture: run by playwright.isolated.config.ts. */
export const isolatedSpecs = [
  '**/category-colors.spec.ts',
  '**/forced-colors.spec.ts',
  '**/guided-questions.spec.ts',
  '**/kit-reader-notes.spec.ts',
  '**/metrics.spec.ts',
  '**/navigation-focus.spec.ts',
  '**/onboarding-intent.spec.ts',
  '**/operational-monitoring.spec.ts',
  '**/overdue-routines.spec.ts',
  '**/passkey.spec.ts',
  '**/process-activity.spec.ts',
  '**/formulas.spec.ts',
  '**/question-joins.spec.ts',
  '**/writing-sql.spec.ts',
  '**/question-steps.spec.ts',
  '**/reader-info.spec.ts',
  '**/recovery-status.spec.ts',
  '**/reduced-motion.spec.ts',
  '**/reflow.spec.ts',
  '**/table-export.spec.ts',
];

/** Looks at the pages as the server gives them: run by playwright.policy.config.ts. */
export const policySpec = '**/policy.spec.ts';

/** Needs a language model: run by playwright.assistant.config.ts. */
export const assistantSpec = '**/assistant.spec.ts';

/** Needs the engine of the lake: run by playwright.lake.config.ts. */
export const lakeSpec = '**/lake.spec.ts';

/**
 * E2E suite (`npm run test:e2e`) — runs against a LIVE stack:
 *
 *   1. Backend on http://localhost:8000, migrated and seeded with the demo
 *      content the specs depend on (Sales Demo dashboard, demo login):
 *
 *        backend/app.sh migrate
 *        backend/app.sh db:seed demo
 *        SERVER_PORT=8000 MD_AUTH_PER_MINUTE=60 backend/app.sh serve
 *
 *   2. Frontend: nothing to start manually — the webServer block below boots
 *      the Vite dev server on :7410 (which proxies /api to :8000) and reuses
 *      an already-running one locally. `vite preview` won't work here: the
 *      preview server has no /api proxy.
 *
 * Unit tests are untouched: vitest only includes src/**\/*.test.ts(x), so
 * nothing in e2e/ runs under `npm test`.
 *
 * Auth and first-value specs use real credentials, so they need the larger
 * MD_AUTH_PER_MINUTE above. Keep the default on reachable installations. Demo
 * sessions are cached per API endpoint and reused by the remaining specs.
 */
export default defineConfig({
  testDir: './e2e',
  testIgnore: ['**/demo-sessions.spec.ts', assistantSpec, policySpec, lakeSpec, ...isolatedSpecs],
  globalSetup: './e2e/global-setup.ts',
  timeout: 30_000,
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  reporter: process.env.CI ? 'github' : 'list',
  use: {
    baseURL: studioUrl,
    trace: 'on-first-retry',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: `npm run dev -- --host 127.0.0.1 --port ${studioPort} --strictPort`,
    url: studioUrl,
    reuseExistingServer: !process.env.CI,
    timeout: 60_000,
  },
});
