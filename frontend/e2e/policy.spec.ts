// The server says what each page may run and load. A page that tries anything else breaks here,
// and not in the browser of who installed it.
import { expect, test as base, type Page } from '@playwright/test';
import { DEMO_EMAIL, DEMO_PASSWORD } from './auth-cache';
import { useEnglishLocale } from './helpers';

/** What the browser refused, in the page and in its iframes. */
const test = base.extend<{ refused: string[] }>({
  refused: [
    async ({ page }, use) => {
      const refused: string[] = [];
      await page.exposeFunction('refusedByPolicy', (what: string) => refused.push(what));
      await page.addInitScript(() => {
        document.addEventListener('securitypolicyviolation', (event) => {
          const tell = window as unknown as { refusedByPolicy(what: string): void };
          tell.refusedByPolicy(
            `${event.effectiveDirective} ${event.blockedURI} ${event.sourceFile}`,
          );
        });
      });
      await use(refused);
    },
    { auto: true },
  ],
});

const settled = (page: Page) => page.waitForLoadState('networkidle');

test.beforeEach(async ({ page }) => useEnglishLocale(page));

async function signedIn(page: Page) {
  const answer = await page.request.post('/api/v1/auth/login', {
    data: { email: DEMO_EMAIL, password: DEMO_PASSWORD },
  });
  const { token } = ((await answer.json()) as { data: { token: string } }).data;
  const headers = { Authorization: `Bearer ${token}` };
  await page.addInitScript(
    (value) => window.sessionStorage.setItem('md.session.token', value),
    token,
  );
  const list = await page.request.get('/api/v1/dashboards', { headers });
  const { data } = (await list.json()) as { data: Array<{ ulid: string; name: string }> };
  const board = data.find((one) => one.name === 'Sales Demo')!.ulid;
  const send = async (path: string, body: object) => {
    const made = await page.request.post(`/api/v1/dashboards/${board}/${path}`, {
      headers,
      data: body,
    });
    expect(made.ok(), await made.text()).toBe(true);
    return ((await made.json()) as { data: { token: string } }).data.token;
  };
  const sources = await page.request.get('/api/v1/datasources', { headers });
  const source = ((await sources.json()) as { data: Array<{ ulid: string }> }).data[0]!.ulid;
  return { board, source, send };
}

test('a script that is not ours does not run, and this suite hears of it', async ({
  page,
  refused,
}) => {
  await page.goto('/login');
  await settled(page);
  expect(refused).toEqual([]);
  const ran = await page.evaluate(async () => {
    const script = document.createElement('script');
    script.textContent = 'window.ranInline = true';
    document.body.append(script);
    const holder = document.createElement('div');
    holder.innerHTML = '<img src="/nothing.png" onerror="window.ranInline = true">';
    document.body.append(holder);
    // The policy does not hold for what the test itself evaluates, only for what comes later.
    const evaluated = await new Promise<boolean>((done) => {
      setTimeout(() => {
        try {
          new Function('return 1')();
          done(true);
        } catch {
          done(false);
        }
      });
    });
    return evaluated || 'ranInline' in window;
  });
  expect(ran).toBe(false);
  await expect.poll(() => refused.length).toBeGreaterThanOrEqual(3);
});

test('the studio needs nothing that the policy refuses', async ({ page, refused }) => {
  const { board } = await signedIn(page);
  await page.goto('/dashboards');
  await expect(page.getByText('Sales Demo').first()).toBeVisible();
  await page.goto(`/dashboards/${board}`);
  await expect(page.getByText('Revenue by month').first()).toBeVisible();
  await settled(page);
  for (const path of [
    `/dashboards/${board}/edit`,
    '/models',
    '/widgets',
    '/connections',
    '/explore',
    '/settings',
  ]) {
    await page.goto(path);
    await expect(page.locator('main, #root > *').first()).toBeVisible();
    await settled(page);
  }
  expect(refused).toEqual([]);
});

test('the SQL editor comes with the studio, and colors what is written', async ({
  page,
  refused,
}) => {
  const foreign: string[] = [];
  page.on('request', (request) => {
    if (/^https?:/.test(request.url()) && new URL(request.url()).hostname !== '127.0.0.1') {
      foreign.push(request.url());
    }
  });
  const { source } = await signedIn(page);
  await page.goto(`/widgets/new?kind=sql&datasource=${source}`);
  const editor = page.locator('.monaco-editor').first();
  await expect(editor).toBeVisible({ timeout: 20_000 });
  await editor.click();
  await page.keyboard.type('SELECT 1 AS one');
  await expect(editor.locator('.view-line span[class*="mtk"]').first()).toBeVisible();
  await settled(page);
  expect(foreign).toEqual([]);
  expect(refused).toEqual([]);
});

test('neither does a public link', async ({ page, refused }) => {
  const { send } = await signedIn(page);
  const token = await send('public-link', { password: 'open for me' });
  await page.goto(`/p/${token}`);
  await expect(page.getByRole('heading', { name: 'This link has a password' })).toBeVisible();
  await expect(page.getByText('Sales Demo')).toHaveCount(0);
  await page.getByLabel('Password').fill('close for me');
  await page.getByRole('button', { name: 'Open' }).click();
  await expect(page.getByRole('alert')).toBeVisible();
  await page.getByLabel('Password').fill('open for me');
  await page.getByRole('button', { name: 'Open' }).click();
  await expect(page.getByText('Revenue by month')).toBeVisible();
  await page.reload();
  await expect(page.getByText('Revenue by month')).toBeVisible();
  await settled(page);
  expect(refused).toEqual([]);
});

test('nor the element in the page of another site', async ({ page, baseURL, refused }) => {
  const { board, send } = await signedIn(page);
  const shop = baseURL!.replace('127.0.0.1', 'localhost');
  let tokens = 0;
  await page.route(`${shop}/shop`, (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: `<!doctype html><script src="${baseURL}/embed.js" async></script>
        <mad-dash dashboard="${board}" token-url="/shop/token" locale="en"></mad-dash>`,
    }),
  );
  await page.route(`${shop}/shop/token`, async (route) => {
    tokens += 1;
    await route.fulfill({ json: { data: { token: await send('embed-token', { ttl: 600 }) } } });
  });
  await page.goto(`${shop}/shop`);
  const inside = page.frameLocator('mad-dash iframe');
  await expect(inside.getByText('Revenue by month')).toBeVisible({ timeout: 20_000 });
  const iframe = page.locator('mad-dash iframe');
  await expect.poll(async () => (await iframe.boundingBox())!.height).toBeGreaterThan(480);
  expect(await iframe.getAttribute('src')).toBe(
    `${baseURL}/embed.html?host=${encodeURIComponent(shop)}`,
  );
  expect(tokens).toBe(1);
  await settled(page);
  expect(refused).toEqual([]);
});

test('a site that nobody allowed shows nothing', async ({ page, baseURL }) => {
  const { board, send } = await signedIn(page);
  const token = await send('embed-token', { ttl: 600 });
  const blocked: string[] = [];
  page.on('console', (message) => {
    if (message.text().includes('frame-ancestors')) blocked.push(message.text());
  });
  // It cannot say that it is another one either: the browser looks at who it is.
  for (const said of ['http://unknown.test', baseURL!.replace('127.0.0.1', 'localhost')]) {
    await page.route('http://unknown.test/', (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: `<!doctype html><iframe title="it" src="${baseURL}/embed.html?host=${encodeURIComponent(said)}"></iframe>`,
      }),
    );
    await page.goto('http://unknown.test/');
    await expect.poll(() => blocked.length).toBeGreaterThan(0);
    blocked.length = 0;
    await page.unroute('http://unknown.test/');
  }
  const asked = await page.request.get(
    `/api/embed/v1/dashboards/${board}?host=${encodeURIComponent('http://unknown.test')}`,
    { headers: { Authorization: `Bearer ${token}` } },
  );
  expect(asked.status()).toBe(403);
});
