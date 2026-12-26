import { expect, test, type Page } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

async function addNote(page: Page) {
  await page.getByRole('button', { name: 'Add text', exact: true }).first().click();
  await page.getByRole('menuitem', { name: 'Text', exact: true }).click();
}
function items(layout: { items?: unknown[] } | unknown[]) {
  return Array.isArray(layout) ? layout : (layout.items ?? []);
}

test('failed autosave stays editable, Done awaits acknowledgement and publish saves first', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const response = await request.post('/api/v1/dashboards', {
    headers,
    data: { name: `Save recovery ${Date.now()}` },
  });
  expect(response.status()).toBe(201);
  const dashboard = (await response.json()).data;
  const path = `/api/v1/dashboards/${dashboard.ulid}`;
  let mode: 'fail' | 'hold' | 'pass' = 'fail';
  let release: (() => void) | undefined;
  let publications = 0;
  page.on('request', (req) => {
    if (req.method() === 'POST' && req.url().endsWith(`${path}/publish`)) publications++;
  });
  await page.route(`**${path}`, async (route) => {
    if (route.request().method() !== 'PATCH') return route.continue();
    if (mode === 'fail')
      return route.fulfill({
        status: 503,
        contentType: 'application/json',
        body: JSON.stringify({
          error: { code: 'http.unexpected', message: 'Simulated unavailable server' },
        }),
      });
    if (mode === 'hold')
      await new Promise<void>((resolve) => {
        release = resolve;
      });
    await route.continue();
  });
  try {
    await page.goto(`/dashboards/${dashboard.ulid}/edit`);
    await expect(page.getByText('Draft saved', { exact: true })).toBeVisible();
    await addNote(page);
    await expect(page.getByRole('alert')).toContainText('Could not save the draft');
    await expect(page).toHaveURL(/\/edit$/);
    await page.screenshot({
      path: testInfo.outputPath('autosave-error-desktop.png'),
      animations: 'disabled',
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByRole('button', { name: 'Retry saving', exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({
      path: testInfo.outputPath('autosave-error-mobile.png'),
      animations: 'disabled',
    });
    mode = 'hold';
    await page.getByRole('button', { name: 'Done', exact: true }).click();
    await expect.poll(() => typeof release).toBe('function');
    await expect(page).toHaveURL(/\/edit$/);
    expect(
      items((await (await request.get(`${path}?mode=draft`, { headers })).json()).data.layout),
    ).toHaveLength(0);
    mode = 'pass';
    release?.();
    await expect(page).toHaveURL(new RegExp(`/dashboards/${dashboard.ulid}$`));
    expect(
      items((await (await request.get(`${path}?mode=draft`, { headers })).json()).data.layout),
    ).toHaveLength(1);

    await page.getByRole('button', { name: 'More actions', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Edit', exact: true }).click();
    await expect(page.getByText('Draft saved', { exact: true })).toBeVisible();
    mode = 'fail';
    await addNote(page);
    await expect(page.getByRole('alert')).toContainText('Could not save the draft');
    await page.getByRole('button', { name: 'Publish', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Publish dashboard', exact: true });
    await dialog.getByRole('button', { name: 'Publish', exact: true }).click();
    await expect(dialog.getByRole('alert')).toContainText('Nothing was published');
    expect(publications).toBe(0);
    mode = 'hold';
    release = undefined;
    await dialog.getByRole('button', { name: 'Publish', exact: true }).click();
    await expect.poll(() => typeof release).toBe('function');
    expect(publications).toBe(0);
    mode = 'pass';
    release?.();
    await expect(dialog).toHaveCount(0);
    expect(publications).toBe(1);
    const published = (await (await request.get(path, { headers })).json()).data;
    expect(items(published.layout)).toHaveLength(2);
    expect(published.publishedVersion).toBe(1);
  } finally {
    mode = 'pass';
    release?.();
    await request.delete(path, { headers });
  }
});

test('failed discard retains changes until restoring the original document succeeds', async ({
  page,
  request,
}) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const response = await request.post('/api/v1/dashboards', {
    headers,
    data: { name: `Discard recovery ${Date.now()}` },
  });
  expect(response.status()).toBe(201);
  const dashboard = (await response.json()).data;
  const path = `/api/v1/dashboards/${dashboard.ulid}`;
  try {
    await page.goto(`/dashboards/${dashboard.ulid}/edit`);
    await expect(page.getByText('Draft saved', { exact: true })).toBeVisible();
    const saved = page.waitForResponse(
      (response) =>
        response.request().method() === 'PATCH' && response.url().endsWith(path) && response.ok(),
    );
    await addNote(page);
    await saved;
    await expect(page.getByRole('status').filter({ hasText: /^Saved / })).toBeVisible();
    await page.route(`**${path}`, (route) =>
      route.request().method() === 'PATCH'
        ? route.fulfill({
            status: 503,
            contentType: 'application/json',
            body: JSON.stringify({
              error: { code: 'http.unexpected', message: 'Simulated unavailable server' },
            }),
          })
        : route.continue(),
    );
    await page.getByRole('button', { name: 'Discard', exact: true }).click();
    await expect(page.getByRole('alert')).toContainText('Could not confirm discarding');
    await expect(page).toHaveURL(/\/edit$/);
    expect(
      items((await (await request.get(`${path}?mode=draft`, { headers })).json()).data.layout),
    ).toHaveLength(1);
    await page.unroute(`**${path}`);
    await page.getByRole('button', { name: 'Retry discarding', exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/dashboards/${dashboard.ulid}$`));
    expect(
      items((await (await request.get(`${path}?mode=draft`, { headers })).json()).data.layout),
    ).toHaveLength(0);
  } finally {
    await request.delete(path, { headers });
  }
});
