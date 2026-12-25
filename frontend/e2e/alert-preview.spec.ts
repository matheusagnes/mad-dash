import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a renamed series is tested before saving and an invalid comparison can be corrected', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const sourceList = (await (await request.get('/api/v1/datasources', { headers })).json()).data;
  const sources = Array.isArray(sourceList) ? sourceList : sourceList.items;
  const source = sources.find((item: { engine: string }) => item.engine === 'sqlite');
  expect(source).toBeTruthy();
  const spec = {
    sql: "SELECT '2026-07' AS month, 100 AS revenue UNION ALL SELECT '2026-08' AS month, 75 AS revenue ORDER BY month",
    params: [],
    map: { xCol: 'month', series: [{ name: 'Sales revenue', col: 'revenue' }] },
    display: { type: 'line' },
  };
  let widgetId: string | undefined;
  let dashboardId: string | undefined;
  let alertId: string | undefined;
  try {
    const widgetResponse = await request.post('/api/v1/widgets', {
      headers,
      data: { name: 'Alert preview journey', kind: 'sql', dataSourceUlid: source.ulid, spec },
    });
    expect(widgetResponse.status()).toBe(201);
    widgetId = (await widgetResponse.json()).data.ulid;
    const dashboardResponse = await request.post('/api/v1/dashboards', {
      headers,
      data: { name: 'Alert preview journey' },
    });
    expect(dashboardResponse.status()).toBe(201);
    dashboardId = (await dashboardResponse.json()).data.ulid;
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
    await page.goto(`/dashboards/${dashboardId}`);
    const cell = page.locator(`[data-widget="${widgetId}"]`);
    await expect(cell.locator('.echart svg')).toBeVisible();
    await cell.getByRole('button', { name: 'Expand', exact: true }).click();
    await page
      .getByRole('dialog', { name: 'Alert preview journey', exact: true })
      .getByRole('button', { name: 'More actions' })
      .click();
    await page.getByRole('menuitem', { name: 'Alerts', exact: true }).click();
    // A closing menu fades out; axe would measure its contrast mid-animation.
    await expect(page.locator('[role="menu"]')).toHaveCount(0);
    const modal = page.getByRole('dialog', { name: 'Threshold alerts' });
    await modal.getByRole('button', { name: 'New alert', exact: true }).click();
    await expect(modal.getByLabel('Metric', { exact: true })).toHaveValue('Sales revenue');
    await expect(modal.getByRole('option', { name: 'revenue', exact: true })).toHaveCount(0);
    await modal.getByLabel('Aggregation', { exact: true }).selectOption('percent_change');
    await modal.getByRole('button', { name: 'Drop greater than 10%' }).click();
    await modal.getByRole('button', { name: 'Test condition', exact: true }).click();
    await expect(modal.getByText('Condition met in this test', { exact: true })).toBeVisible();
    await expect(modal.getByText('-25% < -10%', { exact: true })).toBeVisible();
    await expect(modal.getByText('2026-07: 100 → 2026-08: 75', { exact: true })).toBeVisible();
    expect(
      (await (await request.get(`/api/v1/widgets/${widgetId}/alerts`, { headers })).json()).data,
    ).toEqual([]);
    await page.setViewportSize({ width: 390, height: 844 });
    await modal.getByText('Condition met in this test', { exact: true }).scrollIntoViewIfNeeded();
    expect(await modal.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await page.screenshot({
      path: testInfo.outputPath('alert-preview-mobile.png'),
      animations: 'disabled',
    });
    const audit = await new AxeBuilder({ page })
      .include('[role="dialog"][data-state="open"]')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .analyze();
    await testInfo.attach('alert-preview-accessibility', {
      body: JSON.stringify({ violations: audit.violations, incomplete: audit.incomplete }),
      contentType: 'application/json',
    });
    expect(audit.violations).toEqual([]);
    await modal.getByLabel('Change threshold (%)').fill('-30');
    await expect(modal.getByText('Condition met in this test', { exact: true })).toHaveCount(0);
    await modal.getByRole('button', { name: 'Test condition', exact: true }).click();
    await expect(modal.getByText('Condition not met in this test', { exact: true })).toBeVisible();
    expect(
      (
        await request.patch(`/api/v1/widgets/${widgetId}`, {
          headers,
          data: { spec: { ...spec, sql: spec.sql.replace('2026-07', '2026-06') } },
        })
      ).ok(),
    ).toBe(true);
    await modal.getByRole('button', { name: 'Test condition', exact: true }).click();
    await expect(
      modal.getByText('Could not evaluate this condition', { exact: true }),
    ).toBeVisible();
    await expect(modal.getByText('Condition not met in this test', { exact: true })).toHaveCount(0);
    await modal.getByLabel('Aggregation', { exact: true }).selectOption('sum');
    await modal.getByLabel('Threshold', { exact: true }).fill('200');
    await modal.getByRole('button', { name: 'Test condition', exact: true }).click();
    await expect(modal.getByText('175 < 200', { exact: true })).toBeVisible();
    await modal.getByLabel('Recipients', { exact: true }).fill('ops@example.com');
    await page.keyboard.press('Enter');
    await modal.getByRole('switch', { name: 'Active', exact: true }).click();
    const saved = page.waitForResponse(
      (r) => r.request().method() === 'POST' && r.url().endsWith(`/widgets/${widgetId}/alerts`),
    );
    await modal.getByRole('button', { name: 'Save', exact: true }).click();
    const response = await saved;
    expect(response.status()).toBe(201);
    const alert = (await response.json()).data;
    alertId = alert.ulid;
    expect(alert).toMatchObject({
      metricPath: 'Sales revenue',
      aggregation: 'sum',
      threshold: 200,
      enabled: false,
      lastValue: null,
      lastTriggeredAt: null,
    });
  } finally {
    if (widgetId && alertId)
      await request.delete(`/api/v1/widgets/${widgetId}/alerts/${alertId}`, { headers });
    if (dashboardId) await request.delete(`/api/v1/dashboards/${dashboardId}`, { headers });
    if (widgetId) await request.delete(`/api/v1/widgets/${widgetId}`, { headers });
  }
});
