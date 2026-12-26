// What a click on a number opens: the menu, the records, the levels and the way back, with a
// mouse and with the keyboard, for a member and for a visitor of a public link.
import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

const open = 'Explore the numbers of this card';

async function call<T>(
  request: APIRequestContext,
  method: string,
  path: string,
  data?: unknown,
): Promise<T> {
  const response = await request.fetch(`/api/v1${path}`, {
    method,
    headers: { Authorization: `Bearer ${await demoToken(request)}` },
    data,
  });
  expect(response.ok(), `${method} ${path}: ${await response.text()}`).toBe(true);
  return response.status() === 204 ? (undefined as T) : (await response.json()).data;
}

// The cards load in any order, and each one has its button only after that.
const opener = (page: Page) =>
  page.locator(`[data-widget="${cards[0]}"]`).getByRole('button', { name: open });

test.describe.configure({ mode: 'serial' });

let board = '';
let cards: string[] = [];
let link = '';

test.beforeAll(async ({ request }) => {
  const listed = await call<
    { ulid: string; name: string }[] | { items: { ulid: string; name: string }[] }
  >(request, 'GET', '/datasets');
  const model = (Array.isArray(listed) ? listed : listed.items).find(
    (one) => one.name === 'Sales',
  )!;
  const card = async (name: string, display: object) =>
    (
      await call<{ ulid: string }>(request, 'POST', '/widgets', {
        name,
        kind: 'model',
        datasetUlid: model.ulid,
        spec: { query: { dimensions: ['country'], metrics: ['revenue'] }, display },
      })
    ).ulid;
  cards = [
    await card('Clicked bars', {
      type: 'bar',
      points: { records: ['status', 'total'], by: ['status'], outside: ['records'] },
    }),
    await card('Clicked levels', {
      type: 'table',
      drill: { enabled: true, mode: 'levels', levels: ['status'] },
    }),
  ];
  board = (await call<{ ulid: string }>(request, 'POST', '/dashboards', { name: 'Clicks' })).ulid;
  await call(request, 'PATCH', `/dashboards/${board}`, {
    layout: {
      tabs: [],
      items: cards.map((widget, i) => ({ widget, x: 6 * i, y: 0, w: 6, h: 6 })),
    },
  });
  await call(request, 'POST', `/dashboards/${board}/publish`, {});
  link = (await call<{ token: string }>(request, 'POST', `/dashboards/${board}/public-link`, {}))
    .token;
});

test.afterAll(async ({ request }) => {
  await call(request, 'DELETE', `/dashboards/${board}`);
  for (const ulid of cards) await call(request, 'DELETE', `/widgets/${ulid}`);
});

test('a member goes from a number to its records and back, only with the keyboard', async ({
  page,
  request,
}) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  await page.goto(`/dashboards/${board}`);
  const button = opener(page);
  await button.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('dialog');
  await expect(menu).toBeVisible();

  // Escape closes it, and the focus goes back to where it was.
  await page.keyboard.press('Escape');
  await expect(menu).toHaveCount(0);
  await expect(button).toBeFocused();

  await page.keyboard.press('Enter');
  await menu.getByRole('button', { name: 'Choose a point…' }).press('Enter');
  await menu.getByRole('button', { name: /^BR/ }).press('Enter');
  await menu.getByRole('button', { name: 'See the records' }).press('Enter');
  const way = page.getByRole('navigation', { name: 'The way here' });
  await expect(way).toContainText('BR');
  await expect(page.getByRole('columnheader', { name: /status/i }).first()).toBeVisible();
  await way.getByRole('button', { name: 'Start' }).press('Enter');
  await expect(way).toHaveCount(0);
});

test('a click on a table goes down one level', async ({ page, request }) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  await page.goto(`/dashboards/${board}`);
  const answer = page.waitForResponse(
    (response) => response.url().includes(cards[1]!) && response.url().includes('path'),
  );
  // The first cell of a row has the button of the keyboard in it, which gives it another name.
  await page.locator('table.tbl .data-action').filter({ hasText: /^BR$/ }).first().click();
  expect((await answer).ok()).toBe(true);
  await expect(page.getByRole('navigation', { name: 'The way here' })).toContainText('BR');
});

test('a visitor finds only what the author let out', async ({ page }) => {
  await useEnglishLocale(page);
  await page.goto(`/p/${link}`);
  await opener(page).click();
  const menu = page.getByRole('dialog');
  await menu.getByRole('button', { name: 'Choose a point…' }).click();
  await menu.getByRole('button', { name: /^BR/ }).click();
  await expect(menu.getByRole('button', { name: 'See the records' })).toBeVisible();
  for (const name of [/Break down/, /Compare/, /X-ray/, /Open in Explore/])
    await expect(menu.getByRole('button', { name })).toHaveCount(0);
  await page.keyboard.press('Escape');

  // At the width of a phone the menu stays inside of the screen.
  await page.setViewportSize({ width: 390, height: 844 });
  await opener(page).click();
  const box = (await menu.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(390);
});
