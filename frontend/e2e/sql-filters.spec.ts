import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a filter of SQL is a condition, takes several values and may be left out', async ({
  page,
  request,
}) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const sources = (await (await request.get('/api/v1/datasources', { headers })).json()).data;
  const source = sources.find((entry: { engine: string }) => entry.engine === 'sqlite');
  const created = await request.post('/api/v1/widgets', {
    headers,
    data: {
      name: `Filtered ${Date.now()}`,
      kind: 'sql',
      dataSourceUlid: source.ulid,
      spec: {
        sql: `SELECT status, count(*) AS orders FROM orders
WHERE :when [[AND status IN (:statuses)]]
GROUP BY status ORDER BY status`,
        params: [
          { name: 'when', type: 'date_range', column: 'created_at' },
          { name: 'statuses', type: 'string', multiple: true, kind: 'select', options: ['paid'] },
        ],
        display: { type: 'table' },
      },
    },
  });
  expect(created.status(), await created.text()).toBe(201);
  const widget = (await created.json()).data;
  const cells = page.locator('.tbl tbody tr');
  const board = (
    await (
      await request.post('/api/v1/dashboards', {
        headers,
        data: { name: `Filtered ${Date.now()}` },
      })
    ).json()
  ).data;
  try {
    await page.goto(`/widgets/${widget.ulid}/edit`);
    await page.getByRole('tab', { name: 'SQL', exact: true }).click();
    await page.getByRole('tab', { name: 'Interactions' }).click();
    await page.getByLabel('Options, one per line').fill('paid\ncanceled');
    await page.getByLabel('Default values, one per line').fill('paid');
    const ran = page.waitForResponse((r) => r.url().endsWith('/query'));
    await page.getByRole('button', { name: /^Run/ }).click();
    const answer = await (await ran).json();
    expect(answer.data.rows.map((row: unknown[]) => row[0])).toEqual(['paid']);
    const saved = page.waitForResponse(
      (r) => r.url().endsWith(`/widgets/${widget.ulid}`) && r.request().method() === 'PATCH',
    );
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    expect((await saved).ok()).toBe(true);

    const item = { widget: widget.ulid, x: 0, y: 0, w: 12, h: 6 };
    await request.patch(`/api/v1/dashboards/${board.ulid}`, {
      headers,
      data: { layout: { tabs: [], items: [item] } },
    });
    await page.goto(`/dashboards/${board.ulid}/edit`);
    await page.getByRole('button', { name: 'Filters', exact: true }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: 'statuses' }).click();
    await expect(dialog.getByText('statuses · Select')).toBeVisible();
    await dialog.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dialog).toBeHidden();
    await request.post(`/api/v1/dashboards/${board.ulid}/publish`, { headers });

    await page.goto(`/dashboards/${board.ulid}`);
    await expect(cells).toHaveCount(1);
    await page.getByRole('button', { name: 'statuses: paid' }).click();
    await page.getByRole('checkbox', { name: 'canceled' }).check();
    await expect(cells).toHaveCount(2);
  } finally {
    await request.delete(`/api/v1/dashboards/${board.ulid}`, { headers });
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
  }
});
