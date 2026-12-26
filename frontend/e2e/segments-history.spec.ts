import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a segment is defined once, warns when it changes, and goes back', async ({
  page,
  request,
}) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const models = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
  const sales = models.find((entry: { name: string }) => entry.name === 'Sales');
  const created = await request.post('/api/v1/datasets', {
    headers,
    data: {
      name: `Segments ${Date.now()}`,
      dataSourceUlid: sales.dataSource.ulid,
      definition: sales.definition,
    },
  });
  expect(created.status()).toBe(201);
  const url = `/api/v1/datasets/${(await created.json()).data.ulid}`;
  const { ulid } = (await (await request.get(url, { headers })).json()).data;
  const save = () => page.getByRole('button', { name: 'Save', exact: true }).click();
  const conditions = async () =>
    (await (await request.get(url, { headers })).json()).data.definition.segments;
  let widget = '';
  try {
    await page.goto(`/models/${ulid}?tab=segments`);
    await page.getByRole('button', { name: 'New segment' }).click();
    const form = page.getByRole('dialog', { name: 'New segment' });
    await form.getByLabel('Label').fill('Paid orders');
    await expect(form.getByLabel('Name', { exact: true })).toHaveValue('paid_orders');
    await form.getByRole('combobox', { name: 'Filter field' }).selectOption('status');
    await form.getByLabel('Filter value').fill('paid');
    await form.getByRole('button', { name: 'Create segment' }).click();
    await save();
    await expect.poll(conditions).toMatchObject([{ name: 'paid_orders', label: 'Paid orders' }]);

    // In the explorer it is one choice, without operator or value.
    await page.goto(`/explore?model=${ulid}`);
    await page.getByRole('button', { name: 'Summarize' }).click();
    await page.getByRole('combobox', { name: 'Metric' }).click();
    await page.getByRole('option', { name: 'Orders', exact: true }).click();
    await page.getByRole('button', { name: 'Apply' }).click();
    await page.getByRole('button', { name: 'Filter', exact: true }).click();
    await page.getByRole('combobox', { name: 'Field' }).click();
    await page.getByRole('option', { name: 'Paid orders' }).click();
    const answered = page.waitForResponse(
      (response) =>
        response.url().endsWith('/widgets/preview') &&
        (response.request().postData() ?? '').includes('paid_orders'),
    );
    await page.getByRole('button', { name: 'Apply' }).click();
    expect((await answered).ok()).toBe(true);

    const kept = await request.post('/api/v1/widgets', {
      headers,
      data: {
        name: 'Only the paid ones',
        kind: 'model',
        datasetUlid: ulid,
        spec: {
          query: { dimensions: [], metrics: ['orders'], filters: [{ segment: 'paid_orders' }] },
          display: { type: 'kpis' },
        },
      },
    });
    expect(kept.status(), await kept.text()).toBe(201);
    widget = (await kept.json()).data.ulid;

    await page.goto(`/models/${ulid}?tab=segments`);
    await page.getByRole('button', { name: 'Edit segment Paid orders' }).click();
    await page.getByLabel('Filter value').fill('pending');
    await page.getByRole('button', { name: 'Save segment' }).click();
    await save();
    const warning = page.getByRole('alertdialog');
    await expect(warning).toContainText('Only the paid ones');
    await warning.getByRole('button', { name: 'Save anyway' }).click();
    await expect.poll(conditions).toMatchObject([{ filter: [{ value: 'pending' }] }]);

    await page.getByRole('link', { name: 'History', exact: true }).click();
    await page.getByRole('button', { name: 'Go back to version 2' }).click();
    const asked = page.getByRole('alertdialog');
    await asked.getByRole('button', { name: 'Go back' }).click();
    await expect(asked).toContainText('Only the paid ones');
    await asked.getByRole('button', { name: 'Go back anyway' }).click();
    await expect(page).toHaveURL(new RegExp(`/models/${ulid}$`));
    await expect.poll(conditions).toMatchObject([{ filter: [{ value: 'paid' }] }]);
    await page.getByRole('tab', { name: 'Segments' }).click();
    await page.getByRole('button', { name: 'Edit segment Paid orders' }).click();
    await expect(page.getByLabel('Filter value')).toHaveValue('paid');
  } finally {
    if (widget) await request.delete(`/api/v1/widgets/${widget}`, { headers });
    await request.delete(url, { headers });
  }
});
