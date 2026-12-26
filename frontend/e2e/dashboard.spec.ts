// Dashboard viewing flow over the seeded "Sales Demo" dashboard:
// open → widgets render → apply the global country filter (only bound widgets
// refetch, with the filter value in the params) → export XLSX.
import { expect, test } from '@playwright/test';
import { injectDemoSession, useEnglishLocale } from './helpers';

test.beforeEach(async ({ page, request }) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  await page.goto('/dashboards');
});

test('open Sales Demo, filter by country, export XLSX', async ({ page }) => {
  await page
    .getByRole('link', { name: /Sales Demo/ })
    .first()
    .click();
  await expect(page).toHaveURL(/\/dashboards\/[a-z0-9]{26}$/);

  // Widgets rendered (titles come from seeded data, not i18n).
  await expect(page.getByText('Revenue by month')).toBeVisible({ timeout: 15_000 });
  await expect(page.getByText('Top customers')).toBeVisible();

  // Global filter: the seeded dashboard declares a "Country" select filter
  // (>3 options → native <select>). Applying it must re-render bound widgets
  // with the value inside the params query arg.
  // Wait for a SUCCESSFUL re-render carrying the filter value (any widget —
  // per-widget failures surface in their own cells, not here).
  const filteredRender = page.waitForResponse(
    (response) =>
      response.url().includes('/render') &&
      decodeURIComponent(response.url()).includes('"country":"BR"') &&
      response.ok(),
    { timeout: 15_000 },
  );
  await page.getByLabel('Country', { exact: true }).selectOption('BR');
  await filteredRender;

  // Export reads the query CACHE (no extra requests), so every filtered
  // refetch must have settled first or there is nothing to export yet.
  await page.waitForLoadState('networkidle');
  await expect(page.getByText('Revenue by month')).toBeVisible();
  const download = page.waitForEvent('download');
  // exact: the per-cell "Export PNG" buttons would otherwise match too.
  await page
    .locator('header')
    .filter({ has: page.getByRole('heading', { name: 'Sales Demo', exact: true }) })
    .getByRole('button', { name: 'More actions', exact: true })
    .click();
  await page.getByRole('menuitem', { name: 'Export Excel', exact: true }).click();
  expect((await download).suggestedFilename()).toMatch(/\.xlsx$/);
});
