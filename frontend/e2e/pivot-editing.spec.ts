import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('pivot editing moves fields without dragging and preserves independent totals after saving', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const models = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
  const dataset = models.find((entry: { name: string }) => entry.name === 'Sales');
  expect(dataset).toBeTruthy();
  const dateLabel = dataset.definition.fields.find(
    (field: { name: string }) => field.name === 'order_date',
  ).label;
  const metricLabel = dataset.definition.metrics.find(
    (metric: { name: string }) => metric.name === 'revenue',
  ).label;
  const created = await request.post('/api/v1/widgets', {
    headers,
    data: {
      name: `Pivot editing ${Date.now()}`,
      kind: 'pivot',
      datasetUlid: dataset.ulid,
      spec: {
        pivot: {
          rows: [{ field: 'country' }, { field: 'status' }],
          cols: [{ field: 'order_date', bucket: 'month' }],
          values: [{ metric: 'revenue' }],
          options: { rowTotals: true, colTotals: true, grandTotal: true, rowSubtotals: false },
        },
      },
    },
  });
  expect(created.status()).toBe(201);
  const id = (await created.json()).data.ulid;
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  try {
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto(`/widgets/${id}/edit`);
    await expect(page.locator('.pvt tbody tr').first()).toBeVisible();
    const dateActions = () =>
      page.getByRole('button', { name: new RegExp(`^Actions for ${dateLabel},`) });
    await dateActions().focus();
    await page.keyboard.press('Enter');
    await page.getByRole('menuitem', { name: 'Move to Rows', exact: true }).focus();
    await page.keyboard.press('Enter');
    await expect(dateActions()).toBeFocused();
    await expect(dateActions()).toHaveAccessibleName(/Rows, position 3 of 3/);
    await dateActions().click();
    await page.getByRole('menuitem', { name: 'Move up', exact: true }).click();
    await expect(dateActions()).toBeFocused();
    await expect(dateActions()).toHaveAccessibleName(/Rows, position 2 of 3/);
    const inspector = page.getByRole('complementary', { name: 'Configure analysis' });
    await inspector.getByRole('tab', { name: 'Visual', exact: true }).click();
    await inspector.getByRole('switch', { name: 'Row totals', exact: true }).click();
    await inspector.getByRole('switch', { name: 'Column totals', exact: true }).click();
    await expect(inspector.getByRole('switch', { name: 'Grand total', exact: true })).toBeChecked();
    await inspector.getByRole('tab', { name: 'Interactions', exact: true }).click();
    await inspector.getByRole('tab', { name: 'Visual', exact: true }).click();
    await expect(
      inspector.getByRole('switch', { name: 'Row totals', exact: true }),
    ).not.toBeChecked();
    await expect(
      page.locator('.pvt tfoot').getByText(`Total — ${metricLabel}`, { exact: true }),
    ).toBeVisible();
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText('Changes saved', { exact: true })).toBeVisible();
    const saved = (await (await request.get(`/api/v1/widgets/${id}`, { headers })).json()).data;
    expect(saved.spec.pivot.rows).toEqual([
      { field: 'country' },
      { field: 'order_date', bucket: 'month' },
      { field: 'status' },
    ]);
    expect(saved.spec.pivot.cols).toEqual([]);
    expect(saved.spec.pivot.options).toMatchObject({
      rowTotals: false,
      colTotals: false,
      grandTotal: true,
    });
    await page.locator('.pvt tfoot').scrollIntoViewIfNeeded();
    await page
      .locator('.pvt-scroll')
      .screenshot({ path: testInfo.outputPath('pivot-grand-total.png'), animations: 'disabled' });
    await page.locator('.pvt-scroll').evaluate((element) => element.scrollTo(0, 0));
    await page.screenshot({
      path: testInfo.outputPath('pivot-preferences-desktop.png'),
      fullPage: true,
      animations: 'disabled',
    });
    await page.reload();
    await expect(dateActions()).toHaveAccessibleName(/Rows, position 2 of 3/);
    await page.setViewportSize({ width: 390, height: 844 });
    await dateActions().click();
    await expect(
      page.getByRole('menuitem', { name: 'Move to Columns', exact: true }),
    ).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await expect(page.getByRole('menu')).toHaveCSS('opacity', '1');
    await page.screenshot({
      path: testInfo.outputPath('pivot-actions-mobile.png'),
      fullPage: true,
      animations: 'disabled',
    });
    await page.keyboard.press('Escape');
    await inspector.getByRole('tab', { name: 'Visual', exact: true }).click();
    await inspector.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: testInfo.outputPath('pivot-preferences-mobile.png'),
      fullPage: true,
      animations: 'disabled',
    });
    await page.getByRole('button', { name: 'Theme', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Dark', exact: true }).click();
    await expect(page.locator('html')).toHaveClass(/dark/);
    await inspector.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: testInfo.outputPath('pivot-preferences-dark-mobile.png'),
      fullPage: true,
      animations: 'disabled',
    });
    expect(errors).toEqual([]);
  } finally {
    await request.delete(`/api/v1/widgets/${id}`, { headers });
  }
});
