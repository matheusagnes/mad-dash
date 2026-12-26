import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('reading separates layout publication from results and refreshes with current filters', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const listing = (await (await request.get('/api/v1/dashboards?perPage=100', { headers })).json())
    .data;
  const demo = (Array.isArray(listing) ? listing : listing.items).find(
    (item: { name: string }) => item.name === 'Sales Demo',
  );
  const original = (
    await (await request.get(`/api/v1/dashboards/${demo.ulid}`, { headers })).json()
  ).data;
  const title =
    'Indicadores de vendas e recebimentos para acompanhar o desempenho de todas as filiais';
  const created = await request.post('/api/v1/dashboards', {
    headers,
    data: { name: title },
  });
  expect(created.status()).toBe(201);
  const source = (await created.json()).data;
  try {
    expect(
      (
        await request.patch(`/api/v1/dashboards/${source.ulid}`, {
          headers,
          data: { layout: original.layout, filters: original.filters },
        })
      ).ok(),
    ).toBe(true);
    expect(
      (await request.post(`/api/v1/dashboards/${source.ulid}/publish`, { headers, data: {} })).ok(),
    ).toBe(true);
    await page.goto(`/dashboards/${source.ulid}`);
    const heading = page.getByRole('heading', { name: title, exact: true });
    const header = page.locator('header').filter({ has: heading });
    await expect(heading).toBeVisible();
    await expect(header.getByText(/Layout published on/)).toBeVisible();
    await expect(page.getByText('Revenue by month', { exact: true })).toBeVisible();
    await page.getByLabel('Country', { exact: true }).selectOption('BR');
    await expect(
      header.getByRole('button', { name: 'Refresh results', exact: true }),
    ).toBeEnabled();
    const refresh = page.waitForResponse(
      (response) =>
        response.url().includes('/render') &&
        new URL(response.url()).searchParams.get('dash') === source.ulid &&
        decodeURIComponent(response.url()).includes('"country":"BR"') &&
        response.ok(),
    );
    await header.getByRole('button', { name: 'Refresh results', exact: true }).click();
    await refresh;
    await expect(
      header.getByRole('button', { name: 'Refresh results', exact: true }),
    ).toBeEnabled();
    await expect(header.getByRole('button', { name: 'Subscriptions', exact: true })).toHaveCount(0);
    await page.screenshot({
      path: testInfo.outputPath('dashboard-reading-desktop.png'),
      animations: 'disabled',
    });
    const more = header.getByRole('button', { name: 'More actions', exact: true });
    await more.focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('menuitem', { name: 'Subscriptions', exact: true })).toBeVisible();
    await expect(page.getByRole('menuitem', { name: 'Export Excel', exact: true })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(more).toBeFocused();
    const cell = page
      .locator('[data-widget]')
      .filter({ has: page.getByText('Revenue by month', { exact: true }) });
    await cell.hover();
    await cell.getByRole('button', { name: 'Data information', exact: true }).click();
    const details = page.getByRole('dialog', { name: 'Data information', exact: true });
    await expect(details.getByText(/Result calculated at/)).toBeVisible();
    await expect(
      details.getByText(/do not confirm when the source system last received data/),
    ).toBeVisible();
    await page.keyboard.press('Escape');
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'sm');
    await page.getByRole('main').evaluate((element) => element.scrollTo(0, 0));
    await expect(heading).toBeInViewport();
    const titleBox = await heading.boundingBox();
    expect(titleBox!.height).toBeGreaterThan(30);
    expect(titleBox!.height).toBeLessThanOrEqual(60);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({
      path: testInfo.outputPath('dashboard-reading-mobile.png'),
      animations: 'disabled',
    });
    await more.click();
    await expect(page.getByRole('menuitem', { name: 'Export PDF', exact: true })).toBeVisible();
    await page.screenshot({
      path: testInfo.outputPath('dashboard-reading-menu-mobile.png'),
      animations: 'disabled',
    });
    await page.keyboard.press('Escape');
  } finally {
    await request.delete(`/api/v1/dashboards/${source.ulid}`, { headers });
  }
});
