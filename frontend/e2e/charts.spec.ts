import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a goal and a color reach the public page as the author made them', async ({
  page,
  request,
  browser,
}) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const models = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
  const model = models.find((entry: { name: string }) => entry.name === 'Sales');
  const query = { dimensions: [{ field: 'status' }], metrics: ['revenue', 'orders'], filters: [] };
  const created = await request.post('/api/v1/widgets', {
    headers,
    data: {
      name: `Charted ${Date.now()}`,
      kind: 'model',
      datasetUlid: model.ulid,
      spec: { query, display: { type: 'table', style: {} } },
    },
  });
  expect(created.status()).toBe(201);
  const widget = (await created.json()).data;
  const board = (
    await (
      await request.post('/api/v1/dashboards', {
        headers,
        data: { name: `Charted ${Date.now()}` },
      })
    ).json()
  ).data;
  try {
    await page.goto(`/widgets/${widget.ulid}/edit`);
    await page.getByRole('tab', { name: 'Visual', exact: true }).click();

    await page.getByText('Colors by rule').click();
    await page.getByRole('button', { name: 'Add color' }).click();
    const rule = page.getByRole('group', { name: 'Rule 1' });
    await rule.getByLabel('Column').selectOption('orders');
    await rule.getByLabel('Value', { exact: true }).fill('200');
    await rule.getByLabel('What the color means').fill('Too few');
    const looked = page.locator('.look-neg');
    await expect(looked.first()).toContainText('Too few');

    await page
      .getByRole('tabpanel', { name: 'Visual' })
      .getByText('Goals', { exact: true })
      .click();
    await page.getByRole('button', { name: 'Add goal' }).click();
    const goal = page.getByRole('group', { name: 'Goal 1' });
    await goal.getByLabel('Goal value').fill('100000');
    await goal.getByLabel('Name').fill('of the year');
    await expect(page.getByRole('columnheader', { name: '% of the year' })).toBeVisible();

    const saved = page.waitForResponse(
      (response) =>
        response.url().endsWith(`/api/v1/widgets/${widget.ulid}`) &&
        response.request().method() === 'PATCH',
    );
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    expect((await saved).ok()).toBe(true);

    const item = { widget: widget.ulid, x: 0, y: 0, w: 12, h: 6 };
    const url = `/api/v1/dashboards/${board.ulid}`;
    const layout = { tabs: [], items: [item] };
    expect((await request.patch(url, { headers, data: { layout } })).ok()).toBe(true);
    expect((await request.post(`${url}/publish`, { headers })).ok()).toBe(true);
    const link = (await (await request.post(`${url}/public-link`, { headers })).json()).data;

    const visitor = await browser.newContext({ locale: 'en-US' });
    const outside = await visitor.newPage();
    await outside.goto(`/p/${link.token}`);
    await expect(outside.locator('.look-neg').first()).toContainText('Too few');
    await expect(outside.getByRole('columnheader', { name: '% of the year' })).toBeVisible();
    await visitor.close();
  } finally {
    await request.delete(`/api/v1/dashboards/${board.ulid}`, { headers });
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
  }
});
