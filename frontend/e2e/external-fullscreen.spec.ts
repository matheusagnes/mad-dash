import AxeBuilder from '@axe-core/playwright';
import { writeFile } from 'node:fs/promises';
import { expect, test, type APIRequestContext } from '@playwright/test';
import { demoToken } from './helpers';

async function createDashboard(request: APIRequestContext) {
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const list = (await (await request.get('/api/v1/dashboards?perPage=100', { headers })).json())
    .data;
  const demo = (Array.isArray(list) ? list : list.items).find(
    (d: { name: string }) => d.name === 'Sales Demo',
  );
  const source = (await (await request.get(`/api/v1/dashboards/${demo.ulid}`, { headers })).json())
    .data;
  const created = await request.post('/api/v1/dashboards', {
    headers,
    data: { name: 'External reading test' },
  });
  expect(created.status()).toBe(201);
  const dashboard = (await created.json()).data;
  expect(
    (
      await request.patch(`/api/v1/dashboards/${dashboard.ulid}`, {
        headers,
        data: { layout: source.layout, filters: source.filters },
      })
    ).ok(),
  ).toBe(true);
  expect(
    (
      await request.post(`/api/v1/dashboards/${dashboard.ulid}/publish`, { headers, data: {} })
    ).ok(),
  ).toBe(true);
  return {
    headers,
    dashboard,
    remove: () => request.delete(`/api/v1/dashboards/${dashboard.ulid}`, { headers }),
  };
}

for (const channel of ['embed', 'public'] as const) {
  test(`${channel} reader supports keyboard, narrow screens and failed-refresh recovery`, async ({
    page,
    request,
  }, testInfo) => {
    const fixture = await createDashboard(request);
    try {
      const minted = await request.post(
        `/api/v1/dashboards/${fixture.dashboard.ulid}/${channel === 'embed' ? 'embed-token' : 'public-link'}`,
        { headers: fixture.headers, data: channel === 'embed' ? { ttl: 300 } : {} },
      );
      expect(minted.ok()).toBe(true);
      const { token } = (await minted.json()).data;
      if (channel === 'embed') {
        await page.goto(
          `/embed-demo.html?dash=${fixture.dashboard.ulid}&token=${encodeURIComponent(token)}`,
        );
        await page.locator('select[name="locale"]').selectOption('en');
        await page.getByRole('button', { name: 'Mount', exact: true }).click();
      } else await page.goto(`/p/${token}?lang=en`);
      const root =
        channel === 'embed' ? page.frameLocator('iframe[title="mad-dash dashboard"]') : page;
      const cell = root
        .locator('.ecell')
        .filter({ has: root.getByText('Revenue by month', { exact: true }) });
      await expect(cell.locator('.echart svg')).toBeVisible();
      const expand = cell.getByRole('button', { name: 'Expand', exact: true });
      await expand.focus();
      await page.keyboard.press('Enter');
      const dialog = root.getByRole('dialog', { name: 'Revenue by month', exact: true });
      await expect(dialog.getByRole('button', { name: 'Close', exact: true })).toBeFocused();
      await dialog.getByRole('tab', { name: 'Visualization', exact: true }).focus();
      await page.keyboard.press('ArrowRight');
      await expect(dialog.getByRole('tab', { name: 'Data', exact: true })).toHaveAttribute(
        'aria-selected',
        'true',
      );
      const table = dialog.getByRole('table', { name: 'Data for Revenue by month' });
      await expect(table).toBeVisible();
      const original = await table.getByRole('cell').allTextContents();
      expect(original.length).toBeGreaterThan(2);
      await dialog.getByRole('region', { name: 'Data for Revenue by month' }).focus();
      await page.keyboard.press('Tab');
      await expect(dialog.getByRole('button', { name: 'Refresh', exact: true })).toBeFocused();
      if (channel === 'embed') {
        await dialog.getByRole('button', { name: 'Downloads', exact: true }).click();
        const downloaded = page.waitForEvent('download');
        await root.getByRole('menuitem', { name: 'Export CSV', exact: true }).click();
        expect((await downloaded).suggestedFilename()).toMatch(/\.csv$/);
      } else await expect(dialog.getByRole('button', { name: 'Downloads' })).toHaveCount(0);
      await page.setViewportSize({ width: 390, height: 844 });
      await dialog.getByRole('button', { name: 'Close', exact: true }).focus();
      for (const name of ['Refresh', 'Close'])
        await expect(dialog.getByRole('button', { name, exact: true })).toBeInViewport();
      expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
      await page.screenshot({
        path: testInfo.outputPath(`${channel}-fullscreen-mobile.png`),
        animations: 'disabled',
        mask: channel === 'embed' ? [page.locator('input[name="token"]')] : [],
      });
      if (channel === 'public') {
        const result = await new AxeBuilder({ page })
          .include('[role="dialog"]')
          .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa', 'best-practice'])
          .analyze();
        await writeFile(
          testInfo.outputPath('public-fullscreen-axe.json'),
          JSON.stringify({ violations: result.violations, incomplete: result.incomplete }, null, 2),
        );
        expect(result.violations).toEqual([]);
      }
      const route = `**/api/${channel}/v1/**/render*`;
      await page.route(route, (request) =>
        request.fulfill({
          status: 422,
          json: {
            error: { code: 'query.failed', message: 'The source is temporarily unavailable.' },
          },
        }),
      );
      await dialog.getByRole('button', { name: 'Refresh', exact: true }).click();
      await expect(dialog.getByRole('alert')).toHaveText('Could not draw the analysis.');
      await expect(dialog.getByRole('table')).toHaveCount(0);
      if (channel === 'embed') {
        await dialog.getByRole('button', { name: 'Downloads', exact: true }).click();
        await expect(
          root.getByRole('menuitem', { name: 'Export CSV', exact: true }),
        ).toBeDisabled();
        await page.keyboard.press('Escape');
        await expect(root.getByRole('menu')).toHaveCount(0);
        await expect(dialog).toBeVisible();
      }
      await page.unroute(route);
      await dialog.getByRole('button', { name: 'Refresh', exact: true }).click();
      await expect(dialog.getByRole('table')).toBeVisible();
      expect(await table.getByRole('cell').allTextContents()).toEqual(original);
      await page.keyboard.press('Escape');
      await expect(dialog).toHaveCount(0);
      await expect(expand).toBeFocused();
      await expand.focus();
      await page.keyboard.press('Enter');
      if (channel === 'public') {
        expect(
          (
            await request.delete(`/api/v1/dashboards/${fixture.dashboard.ulid}/public-link`, {
              headers: fixture.headers,
            })
          ).ok(),
        ).toBe(true);
      } else {
        await page.route(route, (request) =>
          request.fulfill({
            status: 401,
            json: { error: { code: 'auth.unauthenticated', message: 'Session expired' } },
          }),
        );
      }
      await dialog.getByRole('button', { name: 'Refresh', exact: true }).click();
      await expect(
        root.getByRole('heading', {
          name: channel === 'public' ? 'Link unavailable' : 'Session expired',
          exact: true,
        }),
      ).toBeVisible();
      await expect(dialog).toHaveCount(0);
      await expect(root.getByRole('table')).toHaveCount(0);
    } finally {
      await fixture.remove();
    }
  });
}
