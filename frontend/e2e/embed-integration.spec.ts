import { readFile } from 'node:fs/promises';
import { expect, test } from '@playwright/test';
import { unzipSync, strFromU8 } from 'fflate';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a software house compares real customer sessions and downloads a configured portal', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const sources = (await (await request.get('/api/v1/datasources', { headers })).json()).data;
  const createdWidget = await request.post('/api/v1/widgets', {
    headers,
    data: {
      name: 'Customer integration comparison',
      kind: 'sql',
      dataSourceUlid: sources.find((item: { engine: string }) => item.engine === 'sqlite').ulid,
      spec: {
        sql: 'SELECT c.name AS customer, SUM(o.total) AS revenue FROM orders o JOIN customers c ON c.id = o.customer_id WHERE c.name = :customer GROUP BY c.name',
        params: [{ name: 'customer', type: 'string', kind: 'search', label: 'Customer' }],
        map: {},
        display: { type: 'table' },
      },
    },
  });
  expect(createdWidget.status(), await createdWidget.text()).toBe(201);
  const widget = (await createdWidget.json()).data;
  const createdDashboard = await request.post('/api/v1/dashboards', {
    headers,
    data: { name: `Integration E2E ${Date.now()}` },
  });
  expect(createdDashboard.status()).toBe(201);
  const dashboard = (await createdDashboard.json()).data;
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  try {
    expect(
      (
        await request.patch(`/api/v1/dashboards/${dashboard.ulid}`, {
          headers,
          data: { layout: { tabs: [], items: [{ widget: widget.ulid, x: 0, y: 0, w: 12, h: 5 }] } },
        })
      ).ok(),
    ).toBe(true);
    expect(
      (await request.post(`/api/v1/dashboards/${dashboard.ulid}/publish`, { headers })).ok(),
    ).toBe(true);
    await page.goto('/settings/integrations');
    await page.getByLabel('Find dashboard').fill(dashboard.name);
    await page.getByLabel('Published dashboard').selectOption(dashboard.ulid);
    await page.getByLabel('Customer parameter').selectOption('customer');
    await page.getByLabel('Customer A', { exact: true }).fill('Ana A.');
    await page.getByLabel('Customer B', { exact: true }).fill('Bruno B.');
    await page.getByRole('button', { name: 'Compare customers', exact: true }).click();
    const first = page.frameLocator('iframe[title="Customer A"]');
    const second = page.frameLocator('iframe[title="Customer B"]');
    await expect(first.getByText('Ana A.', { exact: true })).toBeVisible();
    await expect(second.getByText('Bruno B.', { exact: true })).toBeVisible();
    await expect(first.getByText('Bruno B.', { exact: true })).toHaveCount(0);
    await expect(second.getByText('Ana A.', { exact: true })).toHaveCount(0);
    await page.getByRole('combobox', { name: 'Theme', exact: true }).selectOption('dark');
    await expect(first.locator('html')).toHaveAttribute('data-theme', 'dark');
    await page.getByText('Complete example: backend + React', { exact: true }).click();
    const downloading = page.waitForEvent('download');
    await page.getByRole('button', { name: 'Download integration starter' }).click();
    const download = await downloading;
    const zipPath = testInfo.outputPath('customer-portal.zip');
    await download.saveAs(zipPath);
    const files = unzipSync(await readFile(zipPath));
    expect(JSON.parse(strFromU8(files['config.json']))).toMatchObject({
      dashboard: dashboard.ulid,
      customers: ['Ana A.', 'Bruno B.'],
      theme: { mode: 'dark' },
    });
    expect(files['sdk/MadDashDashboard.tsx']).toBeDefined();
    expect(strFromU8(files['server.mjs'])).not.toContain(headers.Authorization);
    await page.setViewportSize({ width: 390, height: 844 });
    await page
      .getByRole('button', { name: 'Compare customers', exact: true })
      .scrollIntoViewIfNeeded();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({ path: testInfo.outputPath('integration-mobile.png') });
    await page.getByRole('button', { name: 'End comparison' }).click();
    await expect(page.locator('iframe[title="Customer A"]')).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    await request.delete(`/api/v1/dashboards/${dashboard.ulid}`, { headers });
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
  }
});
