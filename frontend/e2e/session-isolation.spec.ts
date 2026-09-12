import { expect, test } from '@playwright/test';
import { loginAsDemo, useEnglishLocale } from './helpers';

test('switching people in one tab cannot display the previous dashboard cache or scratch work', async ({
  page,
  request,
}) => {
  await useEnglishLocale(page);
  const email = `isolated-session-${Date.now()}@example.test`;
  const password = 'Session-isolation-2026!';
  const registration = await request.post('/api/v1/auth/register', {
    data: {
      name: 'Second person',
      email,
      password,
      password_confirmation: password,
      organizationName: 'Separate company',
    },
  });
  expect(registration.status()).toBe(201);
  const { token } = (await registration.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  expect((await request.post('/api/v1/onboarding/skip', { headers })).ok()).toBe(true);
  const create = await request.post('/api/v1/dashboards', {
    headers,
    data: { name: 'Second company dashboard' },
  });
  expect(create.status()).toBe(201);
  const dashboard = (await create.json()).data;
  let release = () => {};
  try {
    await loginAsDemo(page);
    await expect(page.getByText('Sales Demo').first()).toBeVisible();
    // Tab scratch work from the first person must disappear along with memory caches.
    await page.evaluate(() => {
      for (const key of [
        'md.assistant.conversation',
        'md.explore.question',
        'md.explore.handoff',
        'md.sqlHistory',
      ])
        sessionStorage.setItem(key, 'first-person-private');
      localStorage.setItem('md.sqlHistory', 'legacy-private');
    });
    await page.getByRole('button', { name: 'Profile' }).click();
    await page.getByRole('menuitem', { name: 'Sign out' }).click();
    await expect(page).toHaveURL(/\/login$/);
    expect(
      await page.evaluate(() =>
        [
          'md.assistant.conversation',
          'md.explore.question',
          'md.explore.handoff',
          'md.sqlHistory',
        ].map((key) => sessionStorage.getItem(key)),
      ),
    ).toEqual([null, null, null, null]);
    expect(await page.evaluate(() => localStorage.getItem('md.sqlHistory'))).toBeNull();

    // Hold the new person's real list response. Old cached cards must never flash while waiting.
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    let waiting = false;
    await page.route(/\/api\/v1\/dashboards(?:\?.*)?$/, async (route) => {
      if (route.request().method() !== 'GET') return route.continue();
      waiting = true;
      await gate;
      await route.continue();
    });
    // No page.goto/reload: this reuses the same SPA and QueryClient as the first login.
    await page.locator('input[type="email"]').fill(email);
    await page.locator('input[type="password"]').fill(password);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page).toHaveURL(/\/dashboards$/);
    await expect.poll(() => waiting).toBe(true);
    await expect(page.getByText('Sales Demo', { exact: true })).toHaveCount(0);
    await expect(page.getByText('Second company dashboard', { exact: true })).toHaveCount(0);
    release();
    await expect(page.getByText('Second company dashboard', { exact: true })).toBeVisible();
    await expect(page.getByText('Sales Demo', { exact: true })).toHaveCount(0);
  } finally {
    release();
    await page.unrouteAll({ behavior: 'wait' });
    await request.delete(`/api/v1/dashboards/${dashboard.ulid}`, { headers });
  }
});
