import { expect, test } from '@playwright/test';
import { fileURLToPath } from 'node:url';
import { useEnglishLocale } from './helpers';

const fixture = (name: string) =>
  fileURLToPath(new URL(`./fixtures/spreadsheets/${name}`, import.meta.url));

test('a small business selects an Excel sheet and updates the same table through import history', async ({
  page,
  request,
}, testInfo) => {
  const registered = await request.post('/api/v1/auth/register', {
    data: {
      name: 'Spreadsheet review',
      email: `sheets-${Date.now()}@example.test`,
      password: 'Sheets-review-2026!',
      password_confirmation: 'Sheets-review-2026!',
      organizationName: 'Spreadsheet business',
    },
  });
  expect(registered.status()).toBe(201);
  const { token } = (await registered.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  await useEnglishLocale(page);
  await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await page.goto('/getting-started');
  await page.getByRole('button', { name: 'Upload a spreadsheet: Excel, ODS or CSV' }).click();
  await page.getByLabel('Spreadsheet file').setInputFiles(fixture('sales.xlsx'));
  await page.getByLabel('Worksheet', { exact: true }).selectOption('Sales');
  await expect(page.getByText('001', { exact: true })).toBeVisible();
  await expect(page.getByLabel('Type of customer')).toHaveValue('text');
  const firstImport = page.waitForResponse(
    (response) =>
      response.url().endsWith('/uploads/spreadsheet') && response.request().method() === 'POST',
  );
  await page.getByRole('button', { name: 'Upload', exact: true }).click();
  const first = await firstImport;
  expect(first.status()).toBe(201);
  const imported = (await first.json()).data;
  await expect(page.getByText('Your data is ready', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Do this later', exact: true }).click();
  const created = await request.post('/api/v1/widgets', {
    headers,
    data: {
      name: 'Imported total',
      kind: 'sql',
      dataSourceUlid: imported.dataSource.ulid,
      spec: {
        sql: 'SELECT SUM(total) AS amount FROM sales',
        params: [],
        map: { labelCol: 'amount', valueCol: 'amount' },
        display: { type: 'bar' },
      },
    },
  });
  expect(created.status()).toBe(201);
  const widget = (await created.json()).data;
  const render = async () =>
    (await (await request.get(`/api/v1/widgets/${widget.ulid}/render`, { headers })).json()).data
      .block.data[0].value;
  expect(await render()).toBe(30.5); // Warm the actual query cache before replacement.
  await page.goto('/connections');
  await page.getByRole('button', { name: 'Upload spreadsheet', exact: true }).click();
  await page.getByText('Import history', { exact: true }).click();
  await expect(page.getByText('sales.xlsx · Sales')).toBeVisible();
  await page.getByRole('button', { name: 'Update this table' }).click();
  await page.getByLabel('Spreadsheet file').setInputFiles(fixture('sales-updated.xlsx'));
  await page.getByLabel('Worksheet', { exact: true }).selectOption('Sales');
  await expect(page.getByLabel('Table name')).toHaveValue('sales');
  await expect(
    page.getByText('The current table has 2 rows. The new import has 2 rows.'),
  ).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.getByLabel('Type of total').scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath('spreadsheet-review-mobile.png') });
  await page.getByRole('button', { name: 'Upload', exact: true }).click();
  await expect(page.getByText('Your data is ready', { exact: true })).toBeVisible();
  expect(await render()).toBe(300.5);
  const history = (await (await request.get('/api/v1/uploads/history', { headers })).json()).data;
  expect(history.map((entry: { mode: string }) => entry.mode)).toEqual(['replace', 'create']);
  expect(history[0].fileName).toBe('sales-updated.xlsx');
  expect(errors).toEqual([]);
});
