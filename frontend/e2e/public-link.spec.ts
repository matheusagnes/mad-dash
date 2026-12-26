// Public-link channel end-to-end: mint a world-readable link through the API,
// then open /p/{token} as an ANONYMOUS visitor and assert the dashboard
// renders. This is the only channel with no credential at all on the client,
// so the negative assertions matter as much as the positive one: a wrong
// token is a 404 page (never a hint that a dashboard exists), and the payload
// the anonymous page receives carries blocks — never SQL.
//
// It runs same-origin: Vite proxies /api to the backend, mirroring the
// production deploy, where one server has both. `api/public/v1` deliberately
// has no CORS layer, so a cross-origin dev setup would fail here — that is the
// point of the assertion, not an accident of the harness.
import { expect, test } from '@playwright/test';
import { demoToken } from './helpers';

test('an anonymous visitor opens a published dashboard through a public link', async ({
  page,
  request,
}) => {
  const bearer = await demoToken(request);
  const auth = { Authorization: `Bearer ${bearer}` };

  const list = (await (await request.get('/api/v1/dashboards', { headers: auth })).json()) as {
    data: Array<{ ulid: string; name: string }>;
  };
  const dashboard = list.data.find((d) => d.name === 'Sales Demo');
  expect(dashboard, 'seeded "Sales Demo" dashboard not found — run backend/app.sh db:seed demo').toBeTruthy();

  const minted = await request.post(`/api/v1/dashboards/${dashboard!.ulid}/public-link`, {
    headers: auth,
    data: {},
  });
  expect([200, 201]).toContain(minted.status());
  const { token } = ((await minted.json()) as { data: { token: string } }).data;
  expect(token).toMatch(/^[0-9a-f]{64}$/);

  try {
    // The visitor has no session: a fresh context would be identical, and
    // clearing storage proves the page needs nothing from the studio.
    await page.addInitScript(() => {
      window.sessionStorage.clear();
      window.localStorage.clear();
    });

    const payloads: string[] = [];
    page.on('response', async (response) => {
      if (!response.url().includes('/api/public/v1/')) return;
      payloads.push(await response.text().catch(() => ''));
    });

    await page.goto(`/p/${token}`);

    // Seeded widget names are data — they read the same in every locale.
    await expect(page.getByText('Revenue by month')).toBeVisible({ timeout: 20_000 });
    await expect(page.getByText('Orders by status')).toBeVisible();

    // The anonymous channel never ships the query that produced the numbers.
    expect(payloads.length).toBeGreaterThan(0);
    for (const body of payloads) {
      expect(body).not.toMatch(/"sql"\s*:/i);
      expect(body).not.toMatch(/\bselect\b[\s\S]*\bfrom\b/i);
    }

    // A token that was never minted must be indistinguishable from one that
    // was revoked: the page says nothing about what does or does not exist.
    const missing = 'f'.repeat(64);
    const probe = await request.get(`/api/public/v1/dashboards/${missing}`);
    expect(probe.status()).toBe(404);
  } finally {
    await request.delete(`/api/v1/dashboards/${dashboard!.ulid}/public-link`, { headers: auth });
  }
});

test('a name of the data that looks like HTML is only a text in the tooltip', async ({
  page,
  request,
}) => {
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const make = async (path: string, data: object) => {
    const response = await request.post(`/api/v1/${path}`, { headers, data });
    expect(response.ok(), await response.text()).toBe(true);
    return (await response.json()).data;
  };
  const models = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
  const source = models.find((entry: { name: string }) => entry.name === 'Sales').dataSource;
  const name = '<img src=x onerror="window.ran = true">';
  const widget = await make('widgets', {
    name: `Names ${Date.now()}`,
    kind: 'sql',
    dataSourceUlid: source.ulid,
    spec: {
      sql: `SELECT '${name}' AS name, 5 AS total`,
      map: { labelCol: 'name', valueCol: 'total' },
      display: { type: 'donut', style: { legend: 'off' } },
    },
  });
  const board = await make('dashboards', { name: `Names ${Date.now()}` });
  const url = `/api/v1/dashboards/${board.ulid}`;
  try {
    const layout = { tabs: [], items: [{ widget: widget.ulid, x: 0, y: 0, w: 12, h: 6 }] };
    expect((await request.patch(url, { headers, data: { layout } })).ok()).toBe(true);
    await make(`dashboards/${board.ulid}/publish`, {});
    const { token } = await make(`dashboards/${board.ulid}/public-link`, {});

    await page.goto(`/p/${token}`);
    const chart = page.locator('.echart');
    await expect(chart.locator('path').first()).toBeVisible({ timeout: 20_000 });
    const { width, height } = (await chart.boundingBox())!;
    // On the ring: its middle is at 62% of the way to the nearest side.
    const position = { x: width / 2 + (Math.min(width, height) / 2) * 0.62, y: height / 2 };
    await chart.hover({ position });
    await expect(chart.getByText(name)).toBeVisible();
    await expect(chart.locator('img')).toHaveCount(0);
    expect(await page.evaluate(() => 'ran' in window)).toBe(false);
  } finally {
    await request.delete(url, { headers });
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
  }
});
