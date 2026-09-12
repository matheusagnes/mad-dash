import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('an administrator reviews real published dependencies and searches connections on a phone', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const response = await request.get('/api/v1/organizations/current/data-access-inventory', {
    headers,
  });
  expect(response.status()).toBe(200);
  const inventory = (await response.json()).data;
  const source = inventory.connections.find((item: { publications: { name: string }[] }) =>
    item.publications.some((pub) => pub.name === 'Sales Demo'),
  );
  expect(source).toBeTruthy();
  await page.goto('/settings/data-access');
  await expect(page.getByRole('heading', { name: 'Data access', exact: true })).toBeVisible();
  await page
    .getByRole('textbox', { name: 'Search connection, table, model or dashboard' })
    .fill('Sales Demo');
  const card = page
    .getByRole('article')
    .filter({ has: page.getByRole('link', { name: source.name, exact: true }) });
  await expect(card).toBeVisible();
  await card.getByText('View dependencies and impact', { exact: true }).click();
  await expect(card.getByRole('link', { name: 'Sales Demo', exact: true }).first()).toBeVisible();
  await expect(card.getByText(/Current publication/).first()).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await card.scrollIntoViewIfNeeded();
  await page.screenshot({
    path: testInfo.outputPath('data-access-inventory-mobile.png'),
    fullPage: true,
    animations: 'disabled',
  });
  await page.getByRole('button', { name: 'Refresh inventory', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Refresh inventory', exact: true })).toBeEnabled();
  await card.getByRole('link', { name: 'Sales Demo', exact: true }).first().click();
  await expect(page).toHaveURL(/\/dashboards\/[^/]+\/versions$/);
  await expect(page.getByRole('heading', { name: /Sales Demo/ }).first()).toBeVisible();
});
