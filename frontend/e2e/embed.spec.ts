// Embed handshake end-to-end using the host fixture at /embed-demo.html:
// mint a real embed JWT via the API, mount the iframe, and assert the
// dashboard renders inside it — with the token never touching a URL.
import { expect, test } from '@playwright/test';
import { demoToken, useEnglishLocale } from './helpers';

test('a host page can mount an embedded dashboard with an API-minted token', async ({
  page,
  request,
}) => {
  // 1. Server-side steps a real host performs with its own credentials:
  //    login → find the published dashboard → mint a scoped embed token.
  const bearer = await demoToken(request);
  const auth = { Authorization: `Bearer ${bearer}` };

  const list = (await (await request.get('/api/v1/dashboards', { headers: auth })).json()) as {
    data: Array<{ ulid: string; name: string }>;
  };
  const dashboard = list.data.find((d) => d.name === 'Sales Demo');
  expect(dashboard, 'seeded "Sales Demo" dashboard not found — run backend-go/app.sh db:seed demo').toBeTruthy();

  const minted = await request.post(`/api/v1/dashboards/${dashboard!.ulid}/embed-token`, {
    headers: auth,
    data: { ttl: 300 },
  });
  expect(minted.status()).toBe(201);
  const { token } = ((await minted.json()) as { data: { token: string } }).data;

  // 2. The host fixture pre-fills the form from ?dash=&token= (dev-only
  //    convenience — a real host injects the token server-side).
  await useEnglishLocale(page);
  await page.goto(
    `/embed-demo.html?dash=${dashboard!.ulid}&token=${encodeURIComponent(token)}`,
  );
  await page.getByRole('button', { name: 'Mount' }).click();

  // 3. The iframe URL carries no credentials — ever.
  const iframe = page.locator('iframe[title="mad-dash dashboard"]');
  await expect(iframe).toBeVisible();
  expect(await iframe.getAttribute('src')).toBe('/embed.html');

  // 4. Handshake completed (host log) and the dashboard rendered inside the
  //    iframe: seeded widget titles are data, independent of embed locale.
  await expect(page.locator('#log')).toContainText('embed:ready', { timeout: 15_000 });
  await expect(page.locator('#log')).toContainText('host:init');

  const embedded = page.frameLocator('iframe[title="mad-dash dashboard"]');
  await expect(embedded.getByText('Revenue by month')).toBeVisible({ timeout: 20_000 });
  await expect(embedded.getByText('Orders by status')).toBeVisible();
});
