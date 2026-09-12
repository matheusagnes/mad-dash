import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a business user saves and reopens a percentage-drop alert from a real chart', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const dashboards = (await (await request.get('/api/v1/dashboards', { headers })).json()).data;
  const dashboard = dashboards.find((item: { name: string }) => item.name === 'Sales Demo');
  let widgetId: string | undefined;
  let alertId: string | undefined;
  try {
    await page.goto(`/dashboards/${dashboard.ulid}`);
    const cell = page
      .locator('[data-widget]')
      .filter({ has: page.getByText('Revenue by month', { exact: true }) });
    await expect(cell.locator('.echart svg')).toBeVisible();
    widgetId = (await cell.getAttribute('data-widget'))!;
    await cell.getByRole('button', { name: 'Expand', exact: true }).focus();
    await page.keyboard.press('Enter');
    await page
      .getByRole('dialog', { name: 'Revenue by month', exact: true })
      .getByRole('button', { name: 'More actions' })
      .click();
    await page.getByRole('menuitem', { name: 'Alerts', exact: true }).click();
    const modal = page.getByRole('dialog', { name: 'Threshold alerts' });
    await modal.getByRole('button', { name: 'New alert', exact: true }).click();
    await expect(modal.getByRole('option', { name: 'Revenue', exact: true })).toBeAttached();
    await modal.getByLabel('Metric', { exact: true }).selectOption('Revenue');
    await modal.getByLabel('Aggregation', { exact: true }).selectOption('percent_change');
    await expect(modal.getByRole('note')).toContainText('100 to 75');
    await modal.getByRole('button', { name: 'Drop greater than 10%', exact: true }).click();
    await expect(modal.getByLabel('Change threshold (%)')).toHaveValue('-10');
    await modal.getByLabel('Recipients', { exact: true }).fill('ops@example.com');
    await page.keyboard.press('Enter');
    // Browser verification creates a disabled rule; transport behavior is
    // exercised in backend tests with fake mail/channel transports.
    await modal.getByRole('switch', { name: 'Active', exact: true }).click();
    await page.setViewportSize({ width: 390, height: 844 });
    await modal.getByRole('note').scrollIntoViewIfNeeded();
    expect(await modal.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(
      true,
    );
    await page.screenshot({
      path: testInfo.outputPath('percentage-alert-mobile.png'),
      animations: 'disabled',
    });
    const saved = page.waitForResponse(
      (response) =>
        response.request().method() === 'POST' &&
        response.url().endsWith(`/widgets/${widgetId}/alerts`),
    );
    await modal.getByRole('button', { name: 'Save', exact: true }).click();
    const response = await saved;
    expect(response.status()).toBe(201);
    const rule = (await response.json()).data;
    alertId = rule.ulid;
    expect(rule).toMatchObject({
      aggregation: 'percent_change',
      operator: 'lt',
      threshold: -10,
      enabled: false,
    });
    const condition = 'Revenue (Percentage change) < -10%';
    await expect(modal.getByText(condition, { exact: true })).toBeVisible();
    await modal.getByRole('button', { name: `Edit alert ${condition}`, exact: true }).click();
    await expect(modal.getByLabel('Aggregation', { exact: true })).toHaveValue('percent_change');
    await expect(modal.getByLabel('Change threshold (%)')).toHaveValue('-10');
    await expect(modal.getByRole('switch', { name: 'Active', exact: true })).not.toBeChecked();
  } finally {
    if (widgetId && alertId)
      await request.delete(`/api/v1/widgets/${widgetId}/alerts/${alertId}`, { headers });
  }
});
