// From an empty lake to a table that people can use, with the keyboard alone, and what people
// see when something goes wrong. Run with `npm run test:e2e:lake`.
import { execSync } from 'node:child_process';
import { rmSync, renameSync } from 'node:fs';
import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { DEMO_EMAIL, DEMO_PASSWORD } from './helpers';
import { directory, work } from './instance';

const api = process.env.PLAYWRIGHT_API_URL ?? '';
const shop = join(directory, 'files', 'shop.sqlite');

let token = '';

async function call<T>(request: APIRequestContext, method: string, path: string, data?: unknown) {
  const response = await request.fetch(`${api}/api/v1${path}`, {
    method,
    data,
    headers: token === '' ? {} : { Authorization: `Bearer ${token}` },
  });
  expect(response.ok(), `${method} ${path}: ${response.status()}`).toBe(true);

  return ((await response.json()) as { data: T }).data;
}

function change(statement: string): void {
  const database = new DatabaseSync(shop);
  database.exec(statement);
  database.close();
}

/** Goes to it with Tab, as somebody without a mouse. */
async function reach(page: Page, target: Locator): Promise<void> {
  await expect(target).toBeVisible();
  for (let i = 0; i < 80; i++) {
    if (await target.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press('Tab');
  }
  await expect(target).toBeFocused();
}

async function press(page: Page, target: Locator, key = 'Enter'): Promise<void> {
  await expect(target).toBeEnabled();
  await reach(page, target);
  await page.keyboard.press(key);
}

/** Tab gets to the first origin, and the arrows go from one to another. */
async function pick(page: Page, name: RegExp): Promise<void> {
  const wanted = page.getByRole('radio', { name });
  await press(page, page.getByRole('radio').first(), 'Space');
  for (let i = 0; i < 10 && !(await wanted.isChecked()); i++)
    await page.keyboard.press('ArrowDown');
  await expect(wanted).toBeChecked();
}

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name });
const question = (page: Page, name: string) => page.getByRole('heading', { name, level: 2 });

/** Does what waits in the queue until the page says it: a copy sleeps between its steps. */
async function workUntil(target: Locator): Promise<void> {
  await expect(async () => {
    work();
    await expect(target).toBeVisible({ timeout: 2_500 });
  }).toPass({ timeout: 60_000 });
}

test.describe.configure({ mode: 'serial' });

test.beforeAll(async ({ request }) => {
  rmSync(shop, { force: true });
  change(`
    CREATE TABLE orders (id INTEGER PRIMARY KEY, customer TEXT, email TEXT, notes TEXT, total REAL, updated_at DATETIME);
    CREATE INDEX orders_updated ON orders (updated_at);
    CREATE TABLE access_log (id INTEGER PRIMARY KEY, page TEXT);
    INSERT INTO access_log (page) VALUES ('/');
    WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 500)
      INSERT INTO orders SELECT i, 'Customer ' || i, 'person' || i || '@example.com', 'said ' || i, i * 1.5,
        datetime('2026-01-01', '+' || i || ' hours') FROM n;`);
  const session = { email: DEMO_EMAIL, password: DEMO_PASSWORD };
  token = (await call<{ token: string }>(request, 'POST', '/auth/login', session)).token;
  const source = { engine: 'sqlite', mode: 'direct', readOnly: true };
  await call(request, 'POST', '/datasources', { ...source, name: 'Shop', database: shop });
});

test.beforeEach(async ({ page }) => {
  await page.addInitScript((value: string) => {
    window.sessionStorage.setItem('md.session.token', value);
    window.localStorage.setItem('md.locale', 'en');
    window.localStorage.setItem('md.ui', JSON.stringify({ state: { locale: 'en' }, version: 0 }));
  }, token);
});

test('a connection that does not open stops at the first step', async ({ page }) => {
  renameSync(shop, `${shop}.away`);
  try {
    await page.goto('/lake/new');
    await pick(page, /Shop/);
    await press(page, button(page, 'Continue'));
    await expect(page.getByRole('alert')).toContainText('We could not connect to Shop.');
    await expect(page.getByRole('link', { name: 'Fix the connection' })).toBeVisible();
    await expect(question(page, 'Where does the data come from?')).toBeVisible();
  } finally {
    renameSync(`${shop}.away`, shop);
  }
});

test('from an empty lake to a table that people can use', async ({ page }) => {
  await page.goto('/lake');
  await press(page, page.getByRole('link', { name: 'Create my lake' }));
  await pick(page, /Shop/);
  await press(page, button(page, 'Continue'));

  await expect(question(page, 'Which tables do you want to copy?')).toBeFocused();
  await press(page, page.getByRole('checkbox', { name: 'orders' }), 'Space');
  const columns = page.getByText('5 of 6 columns will be copied');
  await press(page, page.locator('summary').filter({ has: columns }));
  await expect(
    page.getByText('People write here by hand.', { exact: false }).first(),
  ).toBeVisible();
  await press(page, button(page, 'Continue'));

  await expect(question(page, 'How often should they be updated?')).toBeFocused();
  await expect(page.getByRole('checkbox', { name: 'Copy only what changed' })).toBeChecked();
  await press(page, button(page, 'Continue'));

  await expect(question(page, 'What should be checked before the data is shown?')).toBeFocused();
  await press(page, page.getByText('Columns that may not be empty', { exact: false }));
  await press(page, page.getByRole('checkbox', { name: 'total' }), 'Space');
  await press(page, button(page, 'Continue'));

  await expect(question(page, 'Is everything right?')).toBeFocused();
  await expect(page.getByText('1 column not copied')).toBeVisible();
  await press(page, button(page, 'Create and copy now'));

  await expect(page).toHaveURL(/\/lake$/);
  await workUntil(page.getByText('up to date'));
  await press(page, page.getByRole('link', { name: 'Use the table Orders' }));
  await expect(page.getByText('Customer 1', { exact: true })).toBeVisible();
  await expect(page.getByText('@example.com', { exact: false })).toHaveCount(0);
});

/** Opens the copy, and asks for it again. */
async function again(page: Page): Promise<void> {
  await page.goto('/lake');
  await press(page, page.getByRole('link', { name: 'Orders', exact: true }));
  await press(page, button(page, 'Update now'));
}

test('data that does not pass a check waits for a person', async ({ page }) => {
  change(
    `INSERT INTO orders VALUES (501, 'Late', 'late@example.com', '', NULL, '2026-02-01 00:00:00')`,
  );
  await again(page);
  const held = page.getByText('There are rows without a value in total: 1.');
  await workUntil(held);
  await expect(page.getByText('Dashboards go on with the data of', { exact: false })).toBeVisible();
  await press(page, button(page, 'Keep the data from before'));
  await expect(held).toHaveCount(0);
  change('DELETE FROM orders WHERE id = 501');
});

test('a database that is away is tried again, and changes nothing that people see', async ({
  page,
}) => {
  renameSync(shop, `${shop}.away`);
  try {
    await again(page);
    await workUntil(
      page.getByText('We did not find the database that it comes from.', { exact: false }),
    );
    await expect(
      page.getByText('We will try again in a few minutes.', { exact: false }),
    ).toBeVisible();
    await expect(
      page.getByText('Dashboards go on with the data of', { exact: false }),
    ).toBeVisible();
    await press(page, button(page, 'Cancel the update'));
    await expect(button(page, 'Update now')).toBeEnabled();
  } finally {
    renameSync(`${shop}.away`, shop);
  }
});

test('a table that changed at the origin says what to review', async ({ page }) => {
  change('DROP INDEX orders_updated; ALTER TABLE orders RENAME COLUMN updated_at TO moved_at');
  await again(page);
  await workUntil(page.getByRole('alert').filter({ hasText: 'The table changed at the origin' }));
  await press(page, page.getByRole('link', { name: 'Review the columns' }));
  // Another column does not take the place of the one that is gone.
  await expect(page.getByRole('checkbox', { name: 'Copy only what changed' })).not.toBeChecked();
  await press(page, button(page, 'Save'));
  await expect(page).toHaveURL(/\/lake\/\w{26}$/);
  await workUntil(page.getByText('up to date'));
});

test('an assistant writes a plan, and nothing is copied until a person approves it', async ({
  page,
  request,
}) => {
  const [shopSource] = (
    await call<{ ulid: string; name: string }[]>(request, 'GET', '/datasources')
  ).filter((source) => source.name === 'Shop');
  const program = await call<{ token: string }>(request, 'POST', '/mcp/tokens', {
    name: 'Program',
    allowedTools: ['propose_lake_plan'],
  });
  const answer = await request.post(`${api}/mcp/v1`, {
    headers: { Authorization: `Bearer ${program.token}` },
    data: {
      jsonrpc: '2.0',
      id: 1,
      method: 'tools/call',
      params: {
        name: 'propose_lake_plan',
        arguments: { dataSourceUlid: shopSource?.ulid, sourceTable: 'access_log' },
      },
    },
  });
  expect(await answer.text()).toContain('/lake/plans/');

  await page.goto('/lake');
  await press(page, page.getByRole('link', { name: 'Copy the table access_log' }));
  await expect(page.getByText('id, page', { exact: true })).toBeVisible();
  await press(page, button(page, 'Approve and copy'));
  await expect(page.getByText('approved', { exact: true })).toBeVisible();
  await press(page, page.getByRole('link', { name: 'See the copy' }));
  await workUntil(page.getByText('up to date'));
});

test('a table is made of blocks, and each one says how many rows go through it', async ({
  page,
}) => {
  await page.goto('/transforms/new');
  await page.getByLabel('What people will call it').fill('Large orders');
  await page.getByLabel('Bring a table').selectOption('orders');
  const steps = page.getByRole('list', { name: 'Steps of the table' });
  await press(page, steps.getByRole('button', { name: 'Add a step after orders' }));
  await page.getByRole('menuitem', { name: 'Filter' }).press('Enter');
  await page.getByLabel('Column of condition 1').selectOption('total');
  await page.getByLabel('Comparison of condition 1').selectOption('>');
  await page.getByLabel('Value of condition 1').fill('300');

  await press(page, button(page, 'See the rows and count them'));
  const filter = page.getByRole('region', { name: 'Block filtered' });
  await expect(filter.getByRole('definition')).toHaveText(['500 rows', '300 rows']);
  await expect(filter.getByText('Customer 201', { exact: true })).toBeVisible();

  // What is saved is a query, and the blocks come back from it.
  await button(page, 'Create and make it now').press('Enter');
  await expect(page).toHaveURL(/\/transforms\/\w{26}$/);
  await workUntil(page.getByText('Fine', { exact: true }));
  await page.goto(`${page.url()}/edit`);
  await expect(steps.getByText('Keeps the rows where total is more than 300')).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole('group', { name: 'Drawing of the table' })).toHaveCount(0);
  await expect(steps.getByRole('listitem')).toHaveCount(2);
  const wider = () => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(await wider()).toBeLessThanOrEqual(0);
});

test('an assistant only proposes a table, and a person approves it', async ({ page, request }) => {
  const program = await call<{ token: string }>(request, 'POST', '/mcp/tokens', {
    name: 'Program of tables',
    allowedTools: ['propose_transform'],
  });
  const answer = await request.post(`${api}/mcp/v1`, {
    headers: { Authorization: `Bearer ${program.token}` },
    data: {
      jsonrpc: '2.0',
      id: 1,
      method: 'tools/call',
      params: {
        name: 'propose_transform',
        arguments: {
          name: 'order_count',
          label: 'Count of orders',
          mode: 'whole',
          sql: 'SELECT count(*) AS how_many FROM orders',
        },
      },
    },
  });
  expect(await answer.text()).toContain('/lake/transform-plans/');

  await page.goto('/lake');
  await press(page, page.getByRole('link', { name: 'Make the table Count of orders' }));
  await press(page, page.locator('summary').filter({ hasText: 'Query' }));
  await expect(page.getByText('SELECT count(*) AS how_many FROM orders')).toBeVisible();
  await press(page, button(page, 'Approve and make'));
  await expect(page.getByText('approved', { exact: true })).toBeVisible();
  await press(page, page.getByRole('link', { name: 'See the table' }));
  await workUntil(page.getByText('Fine', { exact: true }));
});

test('a lake that is stopped says what to do', async ({ page }) => {
  const { PLAYWRIGHT_LAKE_STOP: stop, PLAYWRIGHT_LAKE_START: start } = process.env;
  test.skip(!stop || !start, 'nobody said how to stop the engine');
  execSync(stop ?? '');
  try {
    await page.goto('/lake');
    await expect(page.getByText('There is a little missing for the lake to work')).toBeVisible();
    await expect(
      page.getByText('The service of the lake did not answer.', { exact: false }),
    ).toBeVisible();
    await expect(page.getByRole('link', { name: 'Orders', exact: true })).toBeVisible();
  } finally {
    execSync(start ?? '');
  }
});
