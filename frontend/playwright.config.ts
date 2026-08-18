import { defineConfig, devices } from '@playwright/test'

/**
 * E2E suite (`npm run test:e2e`) — runs against a LIVE stack:
 *
 *   1. Backend on http://localhost:8000, migrated and seeded with the demo
 *      content the specs depend on (Sales Demo dashboard, demo login):
 *
 *        cd backend
 *        php artisan migrate:fresh --force
 *        php artisan db:seed --class=DemoSeeder
 *        php artisan serve
 *
 *   2. Frontend: nothing to start manually — the webServer block below boots
 *      the Vite dev server on :7410 (which proxies /api to :8000) and reuses
 *      an already-running one locally. `vite preview` won't work here: the
 *      preview server has no /api proxy.
 *
 * Unit tests are untouched: vitest only includes src/**\/*.test.ts(x), so
 * nothing in e2e/ runs under `npm test`.
 *
 * Auth throttle: the backend rate-limits auth endpoints at 5/min per IP, and
 * one suite run spends exactly that budget (global-setup mints one token,
 * cached in e2e/.auth/; auth.spec.ts drives four real sign-ups/sign-ins,
 * including a logout test that must NOT share the cached token because
 * logging out revokes it server-side). With zero headroom, a second run
 * inside the same minute — or any stray manual login against the same
 * backend — 429s the login specs. Either wait ~60s, or start the test
 * backend with a raised budget:
 *
 *   MD_AUTH_PER_MINUTE=60 php artisan serve
 *
 * Never raise it on a reachable instance: 5/min is the credential-stuffing
 * budget, not a formality.
 */
export default defineConfig({
  testDir: './e2e',
  globalSetup: './e2e/global-setup.ts',
  timeout: 30_000,
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  reporter: process.env.CI ? 'github' : 'list',
  use: {
    baseURL: 'http://localhost:7410',
    trace: 'on-first-retry',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: 'npm run dev',
    url: 'http://localhost:7410',
    reuseExistingServer: !process.env.CI,
    timeout: 60_000,
  },
})
