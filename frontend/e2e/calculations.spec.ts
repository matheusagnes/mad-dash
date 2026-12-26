import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a number is compared with the period before, and the comparison stays after saving', async ({
  page,
  request,
}) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const models = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
  const model = models.find((entry: { name: string }) => entry.name === 'Sales');
  const created = await request.post('/api/v1/widgets', {
    headers,
    data: {
      name: `Compared ${Date.now()}`,
      kind: 'model',
      datasetUlid: model.ulid,
      spec: {
        query: {
          dimensions: [],
          metrics: ['revenue'],
          filters: [{ field: 'order_date', op: '=', value: 'last-6-months' }],
        },
        display: { type: 'kpis', style: {} },
      },
    },
  });
  expect(created.status()).toBe(201);
  const widget = (await created.json()).data;
  try {
    await page.goto(`/widgets/${widget.ulid}/edit`);
    await page.getByRole('button', { name: 'Add calculation' }).click();
    const form = page.getByRole('dialog');
    await form.getByRole('combobox', { name: 'What to calculate' }).click();
    await page.getByRole('option', { name: 'How much it changed, in %' }).click();
    await form.getByRole('button', { name: 'Add calculation' }).click();
    const comparison = page.locator('.cmp-row');
    await expect(comparison).toHaveText(/^% over previous period[↑↓] [+-][\d.,]+%$/);
    const before = await comparison.innerText();

    const saved = page.waitForResponse(
      (response) =>
        response.url().endsWith(`/api/v1/widgets/${widget.ulid}`) &&
        response.request().method() === 'PATCH',
    );
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    expect((await saved).ok()).toBe(true);
    await page.goto(`/widgets/${widget.ulid}`);
    await expect(comparison).toHaveText(before.replace('\n', ''));

    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  } finally {
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
  }
});
