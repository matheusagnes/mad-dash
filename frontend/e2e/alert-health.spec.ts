import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

// The same isolated backend configuration as the HTTP server. CI uses its .env;
// custom local installations may pass an explicit environment JSON file.
const workerEnv = process.env.PLAYWRIGHT_WORKER_ENV
  ? (JSON.parse(readFileSync(process.env.PLAYWRIGHT_WORKER_ENV, 'utf8')) as Record<string, string>)
  : {};
const backend = fileURLToPath(new URL('../../backend/', import.meta.url));

test('real scheduled outcomes are visible and a corrected rule clears an old failure', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const data = (await (await request.get('/api/v1/datasources', { headers })).json()).data;
  const source = (Array.isArray(data) ? data : data.items).find(
    (item: { engine: string }) => item.engine === 'sqlite',
  );
  let widgetId: string | undefined;
  let dashboardId: string | undefined;
  let alertId: string | undefined;
  const runRule = () =>
    JSON.parse(
      execFileSync(
        process.env.PLAYWRIGHT_PHP || 'php',
        ['tests/Browser/check-alert.php', alertId!],
        {
          cwd: backend,
          env: { ...process.env, ...workerEnv },
          encoding: 'utf8',
          timeout: 15_000,
        },
      ),
    ).evaluation;
  const open = async () => {
    await page.goto(`/dashboards/${dashboardId}`);
    await page
      .locator(`[data-widget="${widgetId}"]`)
      .getByRole('button', { name: 'Expand', exact: true })
      .click();
    await page
      .getByRole('dialog', { name: 'Alert health journey', exact: true })
      .getByRole('button', { name: 'More actions' })
      .click();
    await page.getByRole('menuitem', { name: 'Alerts', exact: true }).click();
    // A closing menu fades out; axe would measure its contrast mid-animation.
    await expect(page.locator('[role="menu"]')).toHaveCount(0);
    return page.getByRole('dialog', { name: 'Threshold alerts' });
  };
  try {
    const widget = await request.post('/api/v1/widgets', {
      headers,
      data: {
        name: 'Alert health journey',
        kind: 'sql',
        dataSourceUlid: source.ulid,
        spec: {
          sql: 'SELECT 12 AS orders',
          params: [],
          display: { type: 'table' },
          map: { columns: [{ key: 'orders', label: 'Orders' }] },
        },
      },
    });
    expect(widget.status()).toBe(201);
    widgetId = (await widget.json()).data.ulid;
    const dashboard = await request.post('/api/v1/dashboards', {
      headers,
      data: { name: 'Alert health journey' },
    });
    expect(dashboard.status()).toBe(201);
    dashboardId = (await dashboard.json()).data.ulid;
    expect(
      (
        await request.patch(`/api/v1/dashboards/${dashboardId}`, {
          headers,
          data: {
            layout: {
              tabs: [],
              items: [{ kind: 'widget', widget: widgetId, x: 0, y: 0, w: 8, h: 6 }],
            },
            filters: [],
          },
        })
      ).ok(),
    ).toBe(true);
    const created = await request.post(`/api/v1/widgets/${widgetId}/alerts`, {
      headers,
      data: {
        metricPath: 'orders',
        aggregation: 'sum',
        operator: 'gt',
        threshold: 20,
        recipients: ['ops@example.com'],
      },
    });
    expect(created.status()).toBe(201);
    alertId = (await created.json()).data.ulid;
    expect(runRule().status).toBe('quiet');
    let modal = await open();
    await expect(modal.getByText('Condition not met', { exact: true })).toBeVisible();
    await expect(modal.getByText(/Last attempt:/)).toBeVisible();
    expect(
      (
        await request.patch(`/api/v1/widgets/${widgetId}/alerts/${alertId}`, {
          headers,
          data: { metricPath: 'removed' },
        })
      ).ok(),
    ).toBe(true);
    expect(runRule()).toMatchObject({ status: 'unavailable', reason: 'metric_unavailable' });
    modal = await open();
    await expect(
      modal.getByText('Condition could not be evaluated', { exact: true }),
    ).toBeVisible();
    await modal.getByText('View details', { exact: true }).click();
    await expect(modal.getByText(/The saved metric is unavailable/)).toBeVisible();
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await modal.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await page.screenshot({
      path: testInfo.outputPath('alert-health-mobile.png'),
      animations: 'disabled',
    });
    const audit = await new AxeBuilder({ page })
      .include('[role="dialog"][data-state="open"]')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .analyze();
    await testInfo.attach('alert-health-accessibility', {
      body: JSON.stringify({ violations: audit.violations, incomplete: audit.incomplete }),
      contentType: 'application/json',
    });
    expect(audit.violations).toEqual([]);
    await modal.getByRole('button', { name: /Edit alert/ }).click();
    await expect(modal.getByRole('option', { name: 'orders', exact: true })).toBeAttached();
    await modal.getByLabel('Metric', { exact: true }).selectOption('orders');
    await modal.getByLabel('Threshold', { exact: true }).fill('10');
    await modal.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(modal.getByText('No evaluation available.', { exact: true })).toBeVisible();
    expect(runRule()).toMatchObject({ status: 'accepted', accepted: 1, failed: 0, skipped: 0 });
    modal = await open();
    await expect(modal.getByText('Sending accepted', { exact: true })).toBeVisible();
    await modal.getByText('View details', { exact: true }).click();
    await expect(modal.getByText(/does not confirm inbox delivery/)).toBeVisible();
    await expect(modal.getByText('Condition could not be evaluated', { exact: true })).toHaveCount(
      0,
    );
  } finally {
    if (widgetId && alertId)
      await request.delete(`/api/v1/widgets/${widgetId}/alerts/${alertId}`, { headers });
    if (dashboardId) await request.delete(`/api/v1/dashboards/${dashboardId}`, { headers });
    if (widgetId) await request.delete(`/api/v1/widgets/${widgetId}`, { headers });
  }
});
