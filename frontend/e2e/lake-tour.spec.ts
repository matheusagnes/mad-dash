// Looks at the lake as somebody who has never seen it, and keeps a picture of each screen.
import { mkdirSync } from 'node:fs';
import { DatabaseSync } from 'node:sqlite';
import { join } from 'node:path';
import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { DEMO_EMAIL, DEMO_PASSWORD } from './helpers';
import { directory, work } from './instance';

const api = process.env.PLAYWRIGHT_API_URL ?? '';
const shop = join(directory, 'files', 'shop.sqlite');
const pictures = 'test-results/tour';
let token = '';
let pt = false;
let n = 0;

const as = async <T>(
  request: APIRequestContext,
  method: string,
  path: string,
  data?: unknown,
  who = token,
) => {
  const r = await request.fetch(`${api}/api/v1${path}`, {
    method,
    data,
    headers: who ? { Authorization: `Bearer ${who}` } : {},
  });
  const text = await r.text();
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${text.slice(0, 400)}`);
  return (text ? JSON.parse(text).data : undefined) as T;
};
const shot = async (page: Page, name: string, full = true) => {
  await page.waitForTimeout(700);
  n += 1;
  await page.screenshot({
    path: `${pictures}/${String(n).padStart(2, '0')}-${name}.png`,
    fullPage: full,
  });
};
const part = async (page: Page, name: string, what: () => Promise<void>) => {
  try {
    await what();
    console.log(`TOUR ok ${name}`);
  } catch (error) {
    console.log(`TOUR FAILED ${name}: ${String(error).slice(0, 700).replaceAll('\n', ' | ')}`);
    await shot(page, `FAILED-${name}`).catch(() => {});
    await page.keyboard.press('Escape').catch(() => {});
  }
};
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name });
const until = (page: Page, text: string) =>
  expect(async () => {
    work();
    await expect(page.getByText(text, { exact: true }).first()).toBeVisible({ timeout: 2500 });
  }).toPass({ timeout: 60_000 });

test('the tour', async ({ page, request, browser }) => {
  test.setTimeout(20 * 60_000);
  page.setDefaultTimeout(12_000);
  mkdirSync(pictures, { recursive: true });
  const db = new DatabaseSync(shop);
  db.exec(`
    DROP TABLE IF EXISTS orders; DROP TABLE IF EXISTS customers;
    CREATE TABLE orders (id INTEGER PRIMARY KEY, customer_id INTEGER, status TEXT, total REAL, ordered_at DATETIME);
    CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT, email TEXT, city TEXT);
    WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 600)
      INSERT INTO orders SELECT i, i % 40 + 1, CASE i % 3 WHEN 0 THEN 'paid' WHEN 1 THEN 'sent' ELSE 'open' END, i * 1.5, datetime('2026-01-01', '+' || i || ' hours') FROM n;
    WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 40)
      INSERT INTO customers SELECT i, 'Customer ' || i, 'person' || i || '@example.com', CASE i % 4 WHEN 0 THEN 'Curitiba' WHEN 1 THEN 'Recife' WHEN 2 THEN 'Lisboa' ELSE 'Quito' END FROM n;`);
  db.close();
  token = (
    await as<{ token: string }>(
      request,
      'POST',
      '/auth/login',
      { email: DEMO_EMAIL, password: DEMO_PASSWORD },
      '',
    )
  ).token;
  await as(request, 'POST', '/datasources', {
    engine: 'sqlite',
    mode: 'direct',
    readOnly: true,
    name: 'Shop',
    database: shop,
  });
  await page.addInitScript((value: string) => {
    const locale = window.localStorage.getItem('tour') ?? 'en';
    window.sessionStorage.setItem('md.session.token', value);
    window.localStorage.setItem('md.locale', locale);
    window.localStorage.setItem('md.ui', JSON.stringify({ state: { locale }, version: 0 }));
  }, token);
  page.on('pageerror', (e) => console.log(`TOUR pageerror ${e.message}`));
  page.on(
    'response',
    (r) =>
      r.status() >= 400 &&
      console.log(`TOUR ${r.status()} ${r.request().method()} ${new URL(r.url()).pathname}`),
  );

  await part(page, 'before anything', async () => {
    await page.goto('/transforms');
    await shot(page, 'generated-without-lake');
    await page.goto('/lake');
    await shot(page, 'lake-empty');
  });
  await part(page, 'copy', async () => {
    await page.getByRole('link', { name: 'Create my lake' }).click();
    await page.getByRole('radio', { name: /Shop/ }).click();
    await shot(page, 'new-1-source');
    await button(page, 'Continue').click();
    await page.getByRole('checkbox', { name: 'orders' }).click();
    await page.getByRole('checkbox', { name: 'customers' }).click();
    await shot(page, 'new-2-tables');
    await button(page, 'Continue').click();
    await shot(page, 'new-3-when');
    await button(page, 'Continue').click();
    await shot(page, 'new-4-checks');
    await button(page, 'Continue').click();
    await shot(page, 'new-5-review');
    await button(page, 'Create and copy now').click();
    await expect(page).toHaveURL(/\/lake$/);
    await shot(page, 'lake-copying');
    await expect(async () => {
      work();
      await expect(page.getByText('up to date')).toHaveCount(2, { timeout: 2500 });
    }).toPass({ timeout: 90_000 });
    await shot(page, 'lake-ready');
    await page.getByRole('link', { name: 'Orders', exact: true }).click();
    await shot(page, 'copy-page');
  });
  await part(page, 'no generated yet', async () => {
    await page.goto('/transforms');
    await shot(page, 'generated-empty');
    await page.goto('/transforms/new');
    await shot(page, 'new-table-blank');
  });
  const saved = async (name: string) => {
    await button(page, 'Create and make it now').click();
    await expect(page).toHaveURL(/\/transforms\/\w{26}$/);
    await shot(page, `${name}-queue`);
    await until(page, 'Fine');
    await shot(page, `${name}-page`);
    return page.url();
  };
  let blocks = '';
  await part(page, 'blocks', async () => {
    await page.goto('/transforms/new');
    await page.getByLabel('What people will call it').fill('Sales by city');
    await page.getByLabel('Bring a table').selectOption('orders');
    await shot(page, 'blocks-1-table');
    const steps = page.getByRole('list', { name: 'Steps of the table' });
    await steps.getByRole('button', { name: 'Add a step after orders' }).click();
    await page.getByRole('menuitem', { name: 'Join' }).click();
    await shot(page, 'blocks-2-join-blank');
    await page.getByLabel('Bring a table').selectOption('customers');
    await steps.getByRole('button', { name: 'Edit joined' }).click();
    await page.getByLabel('Joins with').selectOption('customers');
    await page.getByLabel('Column from before, pair 1').selectOption('customer_id');
    await page.getByLabel('Column of the other side, pair 1').selectOption('id');
    await shot(page, 'blocks-3-join');
    await button(page, 'See the rows and count them').click();
    await page.waitForTimeout(3000);
    await shot(page, 'blocks-4-join-rows');
    await steps.getByRole('button', { name: 'Add a step after joined' }).click();
    await page.getByRole('menuitem', { name: 'Group' }).click();
    await shot(page, 'blocks-5-group-blank');
    await page
      .getByLabel('Group by, 1')
      .selectOption('city')
      .catch(async () => {
        await button(page, 'Add group').click();
        await page.getByLabel('Group by, 1').selectOption('city');
      });
    await page
      .getByLabel('How number 1 is made')
      .selectOption('sum')
      .catch(async () => {
        await button(page, 'Add number').click();
        await page.getByLabel('How number 1 is made').selectOption('sum');
      });
    await page.getByLabel('Column of number 1').selectOption('total');
    await button(page, 'See the rows and count them').click();
    await page.waitForTimeout(3000);
    await shot(page, 'blocks-6-group');
    blocks = await saved('blocks');
  });
  await part(page, 'sql', async () => {
    await page.goto('/transforms/new');
    await page.getByLabel('What people will call it').fill('Paid orders');
    await page.getByRole('button', { name: 'SQL', exact: true }).click();
    await page.locator('.cm-content').click();
    await page.keyboard.type("SELECT id, total, ordered_at FROM orders WHERE status = 'paid'");
    await shot(page, 'sql-1');
    await saved('sql');
  });
  await part(page, 'question', async () => {
    await page.goto('/lake');
    await page.getByRole('link', { name: 'Use the table Orders' }).click();
    await shot(page, 'question-1-table');
    await button(page, 'Compare the top 10 groups').click({ timeout: 6000 });
    await shot(page, 'question-2-guided');
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('What to measure').selectOption({ label: 'Sum of Total' });
    await dialog.getByLabel('Compare by').selectOption({ label: 'Status' });
    await dialog.getByRole('button', { name: 'Create analysis' }).click();
    await page.waitForTimeout(2000);
    await shot(page, 'question-3-explore', false);
    await button(page, 'View SQL').click();
    await page.waitForTimeout(1500);
    await shot(page, 'question-4-sql', false);
  });
  await part(page, 'question of a model', async () => {
    const lake = await as<{ dataSourceUlid: string }>(request, 'GET', '/lake');
    await page.goto(`/models/new?datasource=${lake.dataSourceUlid}&table=orders`);
    await shot(page, 'model-1');
  });
  await part(page, 'python off', async () => {
    await page.goto('/settings/security');
    await shot(page, 'python-1-settings');
    await page.getByRole('switch', { name: /Let Python make tables/ }).click();
    await page.waitForTimeout(800);
    await page.goto('/transforms/new');
    await page.getByLabel('What people will call it').fill('Cities');
    await page.getByRole('radio', { name: 'Python' }).click();
    await shot(page, 'python-2-blank');
    await page.getByRole('checkbox', { name: 'orders' }).click();
    await page
      .getByLabel('Code')
      .fill(
        'def transform(orders):\n    return orders.groupby("status", as_index=False).agg(total=("total", "sum"))\n',
      );
    await button(page, 'Try').click();
    await page.waitForTimeout(8000);
    await shot(page, 'python-3-tried');
    await saved('python');
  });
  await part(page, 'version', async () => {
    await page.goto(`${blocks}/edit`);
    await page.waitForTimeout(1500);
    await shot(page, 'version-1-edit');
    await page
      .getByRole('list', { name: 'Steps of the table' })
      .getByRole('button', { name: 'Edit summary' })
      .click();
    await page.getByLabel('How number 1 is made').selectOption('avg');
    await page.waitForTimeout(1200);
    await button(page, 'Save').click();
    await expect(page).toHaveURL(blocks);
    await until(page, 'Fine');
    await shot(page, 'version-2-saved');
    await button(page, 'Go back to version 1').click();
    await shot(page, 'version-3-back');
    await until(page, 'Fine');
    await shot(page, 'version-4-done');
    await page.goto('/lake');
    await page.getByRole('link', { name: 'Orders', exact: true }).click();
    await button(page, 'Update now').click();
    await until(page, 'up to date');
    await shot(page, 'version-5-of-a-copy');
  });
  await part(page, 'people', async () => {
    const email = `reader-${Date.now()}@example.test`;
    const password = 'a-long-Passw0rd';
    await as(
      request,
      'POST',
      '/auth/register',
      { name: 'Rita', organizationName: 'Hers', email, password, passwordConfirmation: password },
      '',
    );
    await as(request, 'POST', '/organizations/members', { email, role: 'editor' }).catch((e) =>
      console.log(`TOUR ${e}`),
    );
    const lake = await as<{ dataSourceUlid: string }>(request, 'GET', '/lake');
    const sources = await as<{ ulid: string; name: string }[]>(request, 'GET', '/datasources');
    const from = sources.find((s) => s.name === 'Shop');
    console.log(
      `TOUR access ${JSON.stringify(await as(request, 'GET', `/datasources/${from?.ulid}/access`))}`,
    );
    await page.goto(`/connections/${lake.dataSourceUlid}`);
    await shot(page, 'people-1-connection-of-the-lake');
    await page.goto('/settings/groups');
    await shot(page, 'people-2-groups');
    await page.goto(blocks);
    await button(page, 'Open to more people').click();
    await shot(page, 'people-3-ask', false);
    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Open to more people' })
      .click();
    await page.waitForTimeout(1200);
    await shot(page, 'people-4-open');
  });
  await part(page, 'list and lineage', async () => {
    await page.goto('/transforms');
    await shot(page, 'generated-list');
    await page.goto(`${blocks}/inspect`);
    await page.waitForTimeout(3000);
    await shot(page, 'inspect');
  });
  await part(page, 'in portuguese', async () => {
    pt = true;
    await page.evaluate(() => window.localStorage.setItem('tour', 'pt-BR'));
    for (const [name, at] of [
      ['lake', '/lake'],
      ['new-lake', '/lake/new'],
      ['generated', '/transforms'],
      ['new', '/transforms/new'],
      ['page', new URL(blocks).pathname],
      ['edit', `${new URL(blocks).pathname}/edit`],
    ] as const) {
      await page.setViewportSize({ width: 1280, height: 860 });
      await page.goto(at);
      await page.waitForTimeout(1200);
      await shot(page, `pt-${name}`);
      await page.setViewportSize({ width: 390, height: 844 });
      await shot(page, `pt-phone-${name}`);
    }
  });
  expect(pt && browser.isConnected()).toBe(true);
});
