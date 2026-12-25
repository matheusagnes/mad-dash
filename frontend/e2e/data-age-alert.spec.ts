import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('an author tests stale and recovered data, handles future dates, then saves and reopens a disabled alert', async ({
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
  const spec = {
    sql: "SELECT datetime('now', '-30 hours') AS updated_at, 10 AS orders",
    params: [],
    map: {
      columns: [
        { key: 'updated_at', label: 'Updated at' },
        { key: 'orders', label: 'Orders' },
      ],
    },
    display: { type: 'table' },
  };
  let widgetId: string | undefined;
  let dashboardId: string | undefined;
  let alertId: string | undefined;
  try {
    const widget = await request.post('/api/v1/widgets', {
      headers,
      data: { name: 'Latest orders', kind: 'sql', dataSourceUlid: source.ulid, spec },
    });
    expect(widget.status()).toBe(201);
    widgetId = (await widget.json()).data.ulid;
    const dashboard = await request.post('/api/v1/dashboards', {
      headers,
      data: { name: 'Data age journey' },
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
    await page.goto(`/dashboards/${dashboardId}`);
    const cell = page.locator(`[data-widget="${widgetId}"]`);
    await expect(cell.getByRole('columnheader', { name: 'Updated at' })).toBeVisible();
    await cell.getByRole('button', { name: 'Expand', exact: true }).click();
    await page
      .getByRole('dialog', { name: 'Latest orders', exact: true })
      .getByRole('button', { name: 'More actions' })
      .click();
    await page.getByRole('menuitem', { name: 'Alerts', exact: true }).click();
    // A closing menu fades out; axe would measure its contrast mid-animation.
    await expect(page.locator('[role="menu"]')).toHaveCount(0);
    const modal = page.getByRole('dialog', { name: 'Threshold alerts' });
    await modal.getByRole('button', { name: 'New alert', exact: true }).click();
    await expect(modal.getByLabel('Metric', { exact: true })).toHaveValue('orders');
    await modal.getByLabel('Aggregation', { exact: true }).selectOption('age_hours');
    await expect(modal.getByLabel('Date column', { exact: true })).toHaveValue('updated_at');
    await expect(modal.getByLabel('Age threshold (hours)')).toHaveValue('24');
    await modal.getByRole('button', { name: 'Test condition', exact: true }).click();
    await expect(modal.getByText('Condition met in this test', { exact: true })).toBeVisible();
    await expect(modal.getByText(/Latest date in the result:/)).toBeVisible();
    expect(
      (await (await request.get(`/api/v1/widgets/${widgetId}/alerts`, { headers })).json()).data,
    ).toEqual([]);
    await page.setViewportSize({ width: 390, height: 844 });
    await modal.getByText('Condition met in this test', { exact: true }).scrollIntoViewIfNeeded();
    expect(await modal.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await page.screenshot({
      path: testInfo.outputPath('data-age-preview-mobile.png'),
      animations: 'disabled',
    });
    const audit = await new AxeBuilder({ page })
      .include('[role="dialog"][data-state="open"]')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .analyze();
    await testInfo.attach('data-age-accessibility', {
      body: JSON.stringify({ violations: audit.violations, incomplete: audit.incomplete }),
      contentType: 'application/json',
    });
    expect(audit.violations).toEqual([]);
    for (const [modifier, expected] of [
      ['+1 day', 'Could not evaluate this condition'],
      ['-1 hour', 'Condition not met in this test'],
    ]) {
      expect(
        (
          await request.patch(`/api/v1/widgets/${widgetId}`, {
            headers,
            data: { spec: { ...spec, sql: spec.sql.replace('-30 hours', modifier) } },
          })
        ).ok(),
      ).toBe(true);
      await modal.getByRole('button', { name: 'Test condition', exact: true }).click();
      await expect(modal.getByText(expected, { exact: true })).toBeVisible();
      if (modifier === '+1 day')
        await expect(modal.getByText(/The latest date is in the future/)).toBeVisible();
    }
    await modal.getByRole('button', { name: 'More than 48 hours', exact: true }).click();
    await expect(modal.getByText('Condition not met in this test', { exact: true })).toHaveCount(0);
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
      metricPath: 'updated_at',
      aggregation: 'age_hours',
      operator: 'gt',
      threshold: 48,
      enabled: false,
      lastValue: null,
      lastTriggeredAt: null,
    });
    const condition = 'updated_at (Time since latest date (hours)) > 48 h';
    await expect(modal.getByText(condition, { exact: true })).toBeVisible();
    await modal.getByRole('button', { name: `Edit alert ${condition}`, exact: true }).click();
    await expect(modal.getByLabel('Date column', { exact: true })).toHaveValue('updated_at');
    await expect(modal.getByLabel('Age threshold (hours)')).toHaveValue('48');
    await expect(modal.getByRole('switch', { name: 'Active', exact: true })).not.toBeChecked();
  } finally {
    if (widgetId && alertId)
      await request.delete(`/api/v1/widgets/${widgetId}/alerts/${alertId}`, { headers });
    if (dashboardId) await request.delete(`/api/v1/dashboards/${dashboardId}`, { headers });
    if (widgetId) await request.delete(`/api/v1/widgets/${widgetId}`, { headers });
  }
});
