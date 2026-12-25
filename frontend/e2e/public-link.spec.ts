// Public-link channel end-to-end: mint a world-readable link through the API,
// then open /p/{token} as an ANONYMOUS visitor and assert the dashboard
// renders. This is the only channel with no credential at all on the client,
// so the negative assertions matter as much as the positive one: a wrong
// token is a 404 page (never a hint that a dashboard exists), and the payload
// the anonymous page receives carries blocks — never SQL.
//
// It runs same-origin: Vite proxies /api to the backend, mirroring the
// production deploy where Laravel serves the SPA. `api/public/v1` deliberately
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
  expect(dashboard, 'seeded "Sales Demo" dashboard not found — run backend-go/app.sh db:seed demo').toBeTruthy();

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
