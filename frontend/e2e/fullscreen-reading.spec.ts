import AxeBuilder from '@axe-core/playwright';
import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale as setEnglishLocale } from './helpers';

async function visit(page: Page, request: APIRequestContext) {
  await setEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const listing = (await (await request.get('/api/v1/dashboards?perPage=100', { headers })).json())
    .data;
  const demo = (Array.isArray(listing) ? listing : listing.items).find(
    (item: { name: string }) => item.name === 'Sales Demo',
  );
  await page.goto(`/dashboards/${demo.ulid}`);
  const cell = page
    .locator('[data-widget]')
    .filter({ has: page.getByText('Revenue by month', { exact: true }) });
  await expect(cell).toBeVisible();
  await expect(cell.locator('.echart svg').first()).toBeVisible();
  return cell;
}

test('fullscreen supports keyboard tabs, nested alerts, mobile reading and focus return', async ({
  page,
  request,
}, testInfo) => {
  const cell = await visit(page, request);
  const expand = cell.getByRole('button', { name: 'Expand', exact: true });
  await expand.focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Revenue by month', exact: true });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Close', exact: true })).toBeFocused();
  await dialog.getByRole('tab', { name: 'Visualization', exact: true }).focus();
  await page.keyboard.press('ArrowRight');
  await expect(dialog.getByRole('tab', { name: 'Data', exact: true })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await expect(dialog.getByRole('table')).toBeVisible();
  const cells = await dialog.getByRole('cell').allTextContents();
  expect(cells.length).toBeGreaterThan(2);
  await dialog.getByRole('region', { name: 'Data for Revenue by month' }).focus();
  await page.keyboard.press('Tab');
  await expect(dialog.getByRole('button', { name: 'Refresh', exact: true })).toBeFocused();
  const actions = dialog.getByRole('button', { name: 'More actions', exact: true });
  await actions.click();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeVisible();
  await expect(actions).toBeFocused();
  await actions.click();
  await page.getByRole('menuitem', { name: 'Alerts', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Threshold alerts', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeVisible();
  await expect(actions).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(expand).toBeFocused();

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'sm');
  await expand.focus();
  await page.keyboard.press('Enter');
  await dialog.getByRole('tab', { name: 'Data', exact: true }).click();
  expect(await dialog.getByRole('cell').allTextContents()).toEqual(cells);
  for (const name of ['Refresh', 'More actions', 'Close']) {
    await expect(dialog.getByRole('button', { name, exact: true })).toBeInViewport();
  }
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  const audit = await new AxeBuilder({ page })
    .include('[role="dialog"]')
    .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa', 'best-practice'])
    .analyze();
  await testInfo.attach('fullscreen-accessibility', {
    body: JSON.stringify({ violations: audit.violations, incomplete: audit.incomplete }, null, 2),
    contentType: 'application/json',
  });
  expect(audit.violations).toEqual([]);
  await page.screenshot({
    path: testInfo.outputPath('fullscreen-data-mobile.png'),
    animations: 'disabled',
  });
  await page.keyboard.press('Escape');
  await expect(expand).toBeFocused();
});

test('a failed refresh hides old data in fullscreen and its underlying card, then recovers', async ({
  page,
  request,
}) => {
  const cell = await visit(page, request);
  await cell.getByRole('button', { name: 'Expand', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Revenue by month', exact: true });
  await dialog.getByRole('tab', { name: 'Data', exact: true }).click();
  await expect(dialog.getByRole('table')).toBeVisible();
  const widget = await cell.getAttribute('data-widget');
  const route = `**/api/v1/widgets/${widget}/render?*`;
  await page.route(route, (request) =>
    request.fulfill({
      status: 403,
      json: {
        error: {
          code: 'auth.forbidden',
          message: 'Access changed. Refresh after access is restored.',
        },
      },
    }),
  );
  await dialog.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect(dialog.getByRole('alert')).toHaveText('You do not have permission to do that.');
  await expect(dialog.getByRole('table')).toHaveCount(0);
  await dialog.getByRole('button', { name: 'More actions', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: 'Export CSV', exact: true })).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('menu')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(cell.locator('.echart svg')).toHaveCount(0);
  await expect(cell.getByText('No access to this data source.')).toBeVisible();
  await page.unroute(route);
  await cell.getByRole('button', { name: 'Expand', exact: true }).click();
  await dialog.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect(dialog.locator('.echart svg').first()).toBeVisible();
  await expect(dialog.getByRole('alert')).toHaveCount(0);
});

test.describe('touch reading', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });
  test('returns to the card menu after expansion from a touch menu', async ({
    page,
    request,
  }, testInfo) => {
    const cell = await visit(page, request);
    const menu = cell.getByRole('button', { name: 'More actions', exact: true });
    await menu.tap();
    await page.getByRole('menuitem', { name: 'Expand', exact: true }).tap();
    const dialog = page.getByRole('dialog', { name: 'Revenue by month', exact: true });
    await dialog.getByRole('tab', { name: 'Data', exact: true }).tap();
    await expect(dialog.getByRole('table')).toBeVisible();
    await dialog.getByRole('button', { name: 'More actions', exact: true }).tap();
    await expect(page.getByRole('menuitem', { name: 'Export CSV', exact: true })).toBeInViewport();
    await page.screenshot({
      path: testInfo.outputPath('fullscreen-touch-menu.png'),
      animations: 'disabled',
    });
    await page.keyboard.press('Escape');
    await dialog.getByRole('button', { name: 'Close', exact: true }).tap();
    await expect(dialog).toHaveCount(0);
    await expect(menu).toBeFocused();
  });
});

test('a direct expanded link closes to its card and preserves other URL parameters', async ({
  page,
  request,
}) => {
  const cell = await visit(page, request);
  const widget = await cell.getAttribute('data-widget');
  const direct = new URL(page.url());
  direct.searchParams.set('w', widget!);
  direct.searchParams.set('reading', 'kept');
  await page.goto(direct.toString());
  const dialog = page.getByRole('dialog', { name: 'Revenue by month', exact: true });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(dialog).toHaveCount(0);
  expect(new URL(page.url()).searchParams.has('w')).toBe(false);
  expect(new URL(page.url()).searchParams.get('reading')).toBe('kept');
  await expect(cell.getByRole('button', { name: 'Expand', exact: true })).toBeFocused();
});
