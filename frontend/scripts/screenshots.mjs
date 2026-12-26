// Takes the pictures of the README again, with the content of `db:seed enterprise`.
//
//   npm run screenshots              every picture
//   npm run screenshots -- embed     only the ones that are named
//
// Needs a server with that content, built or from ./dev.sh, at MD_SCREENSHOTS_URL
// (http://localhost:8300 when it is not set). SCREENSHOTS_OUTPUT is another place for the files.
/* global document, window -- some of this runs in the page */
import { chromium } from '@playwright/test';
import { mkdir, stat } from 'node:fs/promises';
import path from 'node:path';

const at = process.env.MD_SCREENSHOTS_URL ?? 'http://localhost:8300';
const output = path.resolve(
  process.env.SCREENSHOTS_OUTPUT ?? path.join(import.meta.dirname, '../../docs/screenshots'),
);
const HEAVY = 250 * 1024;

const browser = await chromium.launch();
await mkdir(output, { recursive: true });

const api = await browser.newContext({ baseURL: at });
async function ask(method, address, data, token) {
  const answer = await api.request.fetch(`/api/v1${address}`, {
    method,
    data,
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!answer.ok()) throw new Error(`${method} ${address}: ${answer.status()}`);
  return (await answer.json()).data;
}
const { token } = await ask('POST', '/auth/login', {
  email: 'demo@mad-dash.dev',
  password: 'mad-dash-demo',
});
const listed = async (address) => {
  const found = await ask('GET', address, undefined, token);
  return Array.isArray(found) ? found : found.items;
};
const [boards, cards] = await Promise.all([listed('/dashboards'), listed('/widgets')]);
const called = (all, name) => {
  const found = all.find((one) => one.name === name);
  if (!found) throw new Error(`"${name}" is not there. Run: backend/app.sh db:seed enterprise`);
  return found.ulid;
};

async function open({ phone = false } = {}) {
  const context = await browser.newContext({
    baseURL: at,
    locale: 'en-US',
    colorScheme: 'light',
    reducedMotion: 'reduce',
    ...(phone
      ? {
          viewport: { width: 390, height: 844 },
          deviceScaleFactor: 2,
          isMobile: true,
          hasTouch: true,
        }
      : { viewport: { width: 1440, height: 900 } }),
  });
  await context.addInitScript((value) => {
    // The init script also runs in the frames, and some of them have no storage.
    if (window.top !== window) return;
    sessionStorage.setItem('md.session.token', value);
    localStorage.setItem('md.locale', 'en');
    const state = { theme: 'light', sidebarCollapsed: false, locale: 'en' };
    localStorage.setItem('md.ui', JSON.stringify({ state, version: 0 }));
  }, token);
  return context.newPage();
}

const PICTURES = {
  async dashboard() {
    const page = await open();
    await page.goto(`/dashboards/${called(boards, 'Recurring Revenue')}`);
    return page;
  },
  async 'dashboard-phone'() {
    const page = await open({ phone: true });
    await page.goto(`/dashboards/${called(boards, 'Recurring Revenue')}`);
    return page;
  },
  async 'widget-builder'() {
    const page = await open();
    await page.goto(`/widgets/${called(cards, 'ARR by region (model)')}/edit`);
    return page;
  },
  async 'pivot-builder'() {
    const page = await open();
    await page.goto(`/widgets/${called(cards, 'ARR by segment × quarter')}/edit`);
    return page;
  },
  async embed() {
    const board = called(boards, 'Customer Portal');
    const embed = await ask('POST', `/dashboards/${board}/embed-token`, { ttl: 900 }, token);
    const page = await open();
    await page.goto(`/embed-demo.html?dash=${board}&token=${encodeURIComponent(embed.token)}`);
    await page.locator('select[name="locale"]').selectOption('en');
    await page.locator('select[name="mode"]').selectOption('light');
    await page.getByRole('button', { name: 'Mount', exact: true }).click();
    await page.frameLocator('iframe').getByText('Invoice and seats by month').first().waitFor();
    // The tools of the demo page make room for what a product has around a dashboard.
    await page.addStyleTag({
      content: `
        #cfg, .hint, #log { display: none; }
        .product { display: flex; align-items: center; gap: 28px; padding: 16px 134px; background: #101725; color: #b9c6de; }
        .product b { margin-right: auto; color: #fff; font-size: 17px; }
        .product span:first-of-type { color: #fff; }
        h1 { margin: 24px 0 14px; font-size: 22px; }
        #mount iframe { height: 740px !important; }`,
    });
    await page.evaluate(() => {
      const bar = document.createElement('header');
      bar.className = 'product';
      const name = document.createElement('b');
      name.textContent = 'Acme Cloud';
      const places = ['Usage', 'Team', 'Billing', 'Support'].map((text) => {
        const place = document.createElement('span');
        place.textContent = text;
        return place;
      });
      bar.append(name, ...places);
      document.body.prepend(bar);
      const title = document.createElement('h1');
      title.textContent = 'Your usage';
      document.getElementById('mount').before(title);
    });
    return page;
  },
};

const wanted = process.argv.slice(2);
for (const name of wanted) if (!PICTURES[name]) throw new Error(`No picture is called ${name}.`);
for (const [name, take] of Object.entries(PICTURES)) {
  if (wanted.length > 0 && !wanted.includes(name)) continue;
  const page = await take();
  await page.waitForLoadState('networkidle');
  await page.waitForTimeout(1500); // the charts draw after the answers
  await page.mouse.move(0, 0);
  const file = path.join(output, `${name}.png`);
  await page.screenshot({ path: file, animations: 'disabled' });
  const { size } = await stat(file);
  console.log(`${name}.png ${Math.round(size / 1024)} KB${size > HEAVY ? ' (heavy)' : ''}`);
  await page.context().close();
}
await browser.close();
