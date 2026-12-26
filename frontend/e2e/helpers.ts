// Shared helpers for the e2e suite. Prerequisites: backend on :8000, migrated
// and seeded with the demo content (see playwright.config.ts header comment).
//
// Auth budget: the backend throttles auth endpoints at 5/min per IP (md-auth).
// global-setup.ts mints the demo token ONCE per run (cached in e2e/.auth/,
// gitignored); only auth.spec.ts drives the real login/register UI — every
// other test injects the cached session token instead.
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { expect, type APIRequestContext, type Page } from '@playwright/test';
import { DEMO_EMAIL, DEMO_PASSWORD, readCachedToken, writeCachedToken } from './auth-cache';

export { DEMO_EMAIL, DEMO_PASSWORD };

/**
 * Pin the studio to English before any app script runs, so label-based
 * selectors are stable regardless of the machine/browser locale. Two writes:
 * the i18n detector cache ('md.locale') AND the persisted UI store ('md.ui'),
 * whose stored locale (default pt-BR) overrides the detector on boot.
 */
export async function useEnglishLocale(page: Page): Promise<void> {
  await page.addInitScript(() => {
    window.localStorage.setItem('md.locale', 'en');
    window.localStorage.setItem(
      'md.ui',
      JSON.stringify({
        state: { theme: 'light', sidebarCollapsed: false, locale: 'en' },
        version: 0,
      }),
    );
  });
}

/** UI login with the credentials of the demo content; lands on /dashboards. */
export async function loginAsDemo(page: Page): Promise<void> {
  await page.goto('/login');
  await page.locator('input[type="email"]').fill(DEMO_EMAIL);
  await page.locator('input[type="password"]').fill(DEMO_PASSWORD);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/dashboards$/);
}

/**
 * Demo bearer token — normally the one global-setup cached; falls back to a
 * fresh API login only if the cache vanished mid-run.
 */
export async function demoToken(request: APIRequestContext): Promise<string> {
  const cached = readCachedToken();
  if (cached !== null) return cached;

  const response = await request.post('/api/v1/auth/login', {
    data: { email: DEMO_EMAIL, password: DEMO_PASSWORD },
  });
  expect(response.ok(), 'demo login failed — did you run backend-go/app.sh db:seed demo?').toBe(
    true,
  );
  const { token } = ((await response.json()) as { data: { token: string } }).data;
  writeCachedToken(token);

  return token;
}

/**
 * Authenticate without the login UI: place the bearer token where the session
 * store rehydrates it from (sessionStorage) before any app script runs. The
 * boot gate then validates it against /auth/me and lands authed.
 */
export async function injectDemoSession(page: Page, request: APIRequestContext): Promise<void> {
  const token = await demoToken(request);
  await page.addInitScript((value: string) => {
    window.sessionStorage.setItem('md.session.token', value);
  }, token);
}

/**
 * Runs an alert or a subscription at once: the suite cannot wait for its hour. The helper reads
 * backend-go/.env, as the server does when it is started with backend-go/app.sh.
 */
export function runNow(kind: 'alert' | 'subscription', ulid: string): void {
  execFileSync('go', ['run', './tests/browser', kind, ulid], {
    cwd: fileURLToPath(new URL('../../backend-go/', import.meta.url)),
    timeout: 60_000,
  });
}
