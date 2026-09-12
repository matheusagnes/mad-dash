import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('editing a saved metric keeps its real calculation and preserves list conditions', async ({
  page,
  request,
}) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const sources = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
  const source = sources.find((entry: { name: string }) => entry.name === 'Sales');
  expect(source).toBeTruthy();
  const created = await request.post('/api/v1/datasets', {
    headers,
    data: {
      name: `Metric conditions ${Date.now()}`,
      dataSourceUlid: source.dataSource.ulid,
      definition: source.definition,
    },
  });
  expect(created.status()).toBe(201);
  const model = (await created.json()).data;
  const metric = model.definition.metrics.find(
    (entry: { name: string }) => entry.name === 'revenue',
  );
  expect(metric.filter[0]).toEqual({ field: 'status', op: '=', value: 'paid' });
  const preview = async () => {
    const response = await request.post(`/api/v1/datasets/${model.ulid}/preview`, {
      headers,
      data: { query: { dimensions: [], metrics: ['revenue'] } },
    });
    expect(response.ok()).toBe(true);
    return (await response.json()).data;
  };
  try {
    const before = await preview();
    await page.goto(`/models/${model.ulid}?tab=metrics`);
    await page.getByRole('button', { name: 'Edit revenue', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Edit metric' });
    await expect(dialog.getByRole('combobox', { name: 'Operator' })).toHaveValue('=');
    await dialog.getByRole('combobox', { name: 'Operator' }).selectOption('in');
    await expect(dialog.getByRole('textbox', { name: 'Value 1 of condition 1' })).toHaveValue(
      'paid',
    );
    await dialog.getByRole('button', { name: 'Save metric', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    const savedResponse = page.waitForResponse(
      (response) =>
        response.url().endsWith(`/api/v1/datasets/${model.ulid}`) &&
        response.request().method() === 'PATCH',
    );
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    expect((await savedResponse).ok()).toBe(true);
    const persisted = (
      await (await request.get(`/api/v1/datasets/${model.ulid}`, { headers })).json()
    ).data;
    expect(
      persisted.definition.metrics.find((entry: { name: string }) => entry.name === 'revenue')
        .filter[0],
    ).toEqual({ field: 'status', op: 'in', value: ['paid'] });
    expect(await preview()).toEqual(before);
    await page.reload();
    await page.getByRole('button', { name: 'Edit revenue', exact: true }).click();
    await expect(dialog.getByRole('textbox', { name: 'Value 1 of condition 1' })).toHaveValue(
      'paid',
    );
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
  } finally {
    await request.delete(`/api/v1/datasets/${model.ulid}`, { headers });
  }
});
