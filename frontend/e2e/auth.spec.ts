// Auth flows against the live stack: register, login, logout.
//
// This is the ONLY spec that drives the real login/register forms — the
// backend throttles auth at 5/min per IP, so other specs inject their session
// via helpers.injectDemoSession instead.
import { expect, test } from '@playwright/test';
import { loginAsDemo, useEnglishLocale } from './helpers';

test.beforeEach(async ({ page }) => {
  await useEnglishLocale(page);
});

test('a visitor can register through the UI', async ({ page }) => {
  await page.goto('/register');

  // Unique per run — the backend keeps the user; no cleanup needed for e2e.
  const email = `e2e+${Date.now()}@example.com`;
  await page.locator('input[autocomplete="name"]').fill('E2E User');
  await page.locator('input[autocomplete="organization"]').fill('E2E Org');
  await page.locator('input[type="email"]').fill(email);
  await page.locator('input[type="password"]').nth(0).fill('e2e-password-1');
  await page.locator('input[type="password"]').nth(1).fill('e2e-password-1');
  await page.getByRole('button', { name: 'Create account' }).click();

  // A brand-new organization has nothing in it, so the studio opens on the
  // setup checklist instead of an empty dashboard list. It happens ONCE per
  // member per workspace (server-side `started_at`) — see FirstRunGate.
  await expect(page).toHaveURL(/\/primeiros-passos$/);
  await expect(page.getByText('Connect your data')).toBeVisible();

  // The rest of the first-run contract rides on this ONE registration: the
  // auth endpoints are throttled at 5/min per IP, so a second spec that
  // registered again would spend the whole suite's budget.
  await page.getByRole('button', { name: 'Skip for now' }).click();
  await expect(page).toHaveURL(/\/dashboards$/);

  // Coming back to the landing route must NOT bounce into the flow again.
  await page.goto('/dashboards');
  await expect(page).toHaveURL(/\/dashboards$/);

  // …and the checklist stays reachable on purpose, from the help menu.
  await page.getByRole('button', { name: 'Help' }).click();
  await page.getByRole('menuitem', { name: 'Getting started' }).click();
  await expect(page).toHaveURL(/\/primeiros-passos$/);
});

test('registration works via the API and the new session boots the studio', async ({
  page,
  request,
}) => {
  const email = `e2e+${Date.now()}@example.com`;
  const response = await request.post('/api/v1/auth/register', {
    data: {
      name: 'E2E User',
      email,
      password: 'e2e-password-1',
      password_confirmation: 'e2e-password-1',
      organizationName: 'E2E Org',
    },
  });
  expect(response.status()).toBe(201);
  const { token, user } = ((await response.json()) as {
    data: { token: string; user: { email: string } };
  }).data;
  expect(user.email).toBe(email);

  // The fresh token authenticates the SPA (fresh org — empty dashboard list).
  await page.addInitScript((value: string) => {
    window.sessionStorage.setItem('md.session.token', value);
  }, token);
  // Fresh org, so the first-run gate takes over the landing route — the
  // point of this spec is that the token boots the studio at all.
  await page.goto('/dashboards');
  await expect(page).toHaveURL(/\/(dashboards|primeiros-passos)$/);
});

test('the demo user can log in and sees the seeded dashboard', async ({ page }) => {
  await loginAsDemo(page);
  await expect(page.getByText('Sales Demo').first()).toBeVisible();
});

test('logging out returns to the login screen and drops the session', async ({ page }) => {
  // Deliberately a FRESH UI login (not the shared injected session): logging
  // out revokes the token server-side, which would kill every other spec
  // running in parallel on the shared cached token.
  await loginAsDemo(page);
  await expect(page.getByText('Sales Demo').first()).toBeVisible();

  // User menu (trigger is the avatar button labeled "Profile") → Sign out.
  await page.getByRole('button', { name: 'Profile' }).click();
  await page.getByRole('menuitem', { name: 'Sign out' }).click();

  await expect(page).toHaveURL(/\/login$/);

  // The session token is gone — a protected route bounces back to /login.
  await page.goto('/dashboards');
  await expect(page).toHaveURL(/\/login$/);
});
