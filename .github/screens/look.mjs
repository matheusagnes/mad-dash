// Takes a picture of the pages of the studio, and writes down what went wrong in each one.
import { chromium } from '@playwright/test';
import { mkdirSync, writeFileSync } from 'node:fs';

const at = 'http://localhost:8300';
mkdirSync('screens', { recursive: true });
const browser = await chromium.launch();
const report = [];

async function open(options, theme) {
  const context = await browser.newContext({ locale: 'pt-BR', timezoneId: 'America/Sao_Paulo', ...options });
  await context.addInitScript((chosen) => {
    localStorage.setItem('md.locale', 'pt-BR');
    localStorage.setItem('md.ui', JSON.stringify({ state: { theme: chosen, sidebarCollapsed: false, locale: 'pt-BR' }, version: 0 }));
  }, theme);
  const page = await context.newPage();
  page.wrong = [];
  page.on('console', (m) => m.type() === 'error' && page.wrong.push('console: ' + m.text().slice(0, 200)));
  page.on('pageerror', (e) => page.wrong.push('error: ' + String(e).slice(0, 200)));
  page.on('response', (r) => r.status() >= 400 && page.wrong.push(`${r.status()} ${r.request().method()} ${r.url().replace(at, '').slice(0, 140)}`));
  return page;
}

async function shot(page, name, path, before) {
  page.wrong.length = 0;
  try {
    if (path) await page.goto(at + path, { waitUntil: 'networkidle', timeout: 25_000 }).catch(() => page.wrong.push('never idle'));
    if (before) await before();
    await page.waitForTimeout(700);
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    if (wide > 1) page.wrong.push(`${wide}px wider than the screen`);
    // The pages scroll inside of an element.
    const height = await page.evaluate(() => Math.max(...[...document.querySelectorAll('*')].map((e) => (e.clientHeight > 300 && getComputedStyle(e).overflowY !== 'visible' ? e.scrollHeight : 0)), document.documentElement.scrollHeight));
    const size = page.viewportSize();
    await page.setViewportSize({ width: size.width, height: Math.min(Math.max(height + 80, size.height), 3600) });
    await page.waitForTimeout(900);
    await page.screenshot({ path: `screens/${name}.png` });
    await page.setViewportSize(size);
  } catch (error) {
    page.wrong.push('failed: ' + String(error).slice(0, 300));
  }
  report.push({ name, path: path ?? page.url().replace(at, ''), wrong: [...new Set(page.wrong)] });
}

const login = await open({ viewport: { width: 1440, height: 900 } }, 'light');
await shot(login, '00-login', '/login');
const answer = await login.request.post(at + '/api/v1/auth/login', { data: { email: 'demo@mad-dash.dev', password: 'mad-dash-demo' } });
const { token } = (await answer.json()).data;
const headers = { Authorization: 'Bearer ' + token };
const get = async (path) => (await (await login.request.get(at + path, { headers })).json()).data;
const send = async (method, path, data) => {
  const r = await login.request.fetch(at + path, { method, headers, data });
  const text = await r.text();
  if (!r.ok()) report.push({ name: 'api', path: `${method} ${path}`, wrong: [`${r.status()} ${text.slice(0, 300)}`] });
  try { return JSON.parse(text).data; } catch { return null; }
};
async function inside(options, theme) {
  const page = await open(options, theme);
  await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
  return page;
}

const desk = await inside({ viewport: { width: 1440, height: 900 } }, 'light');
const pages = ['/home', '/dashboards', '/widgets', '/browse', '/models', '/glossary', '/connections', '/linhas-do-tempo', '/lixeira', '/linhagem', '/explore', '/kits', '/operations'];
for (const path of pages) await shot(desk, '10' + path.replaceAll('/', '-'), path);
const list = async (path) => { const found = await get(path); return Array.isArray(found) ? found : (found?.items ?? found?.dashboards ?? found?.data ?? []); };
const boards = await list('/api/v1/dashboards');
for (const [i, board] of boards.slice(0, 14).entries()) await shot(desk, `20-board-${i}`, '/dashboards/' + board.ulid);
const models = await list('/api/v1/datasets');
if (models[0]) await shot(desk, '30-model', '/models/' + models[0].ulid);
const widgets = await list('/api/v1/widgets');
if (widgets[0]) await shot(desk, '31-widget-edit', '/widgets/' + widgets[0].ulid + '/edit');

await shot(desk, '40-settings', '/settings');
const sections = await desk.evaluate(() => [...new Set([...document.querySelectorAll('a[href^="/settings"]')].map((a) => a.getAttribute('href')))]);
for (const path of sections) await shot(desk, '41' + path.replaceAll('/', '-').replace(/[?=&]/g, '_'), path);

const chosen = boards[0];
if (chosen) {
  const theme = await send('POST', '/api/v1/organizations/current/themes', { name: 'Noite', body: {} });
  report.push({ name: 'theme', path: String(JSON.stringify(theme)).slice(0, 300), wrong: [] });
  const link = await send('POST', `/api/v1/dashboards/${chosen.ulid}/public-link`, { password: 'segredo1', lastDay: '2027-12-31' });
  if (link?.token) {
    const visitor = await open({ viewport: { width: 1440, height: 900 } }, 'light');
    await shot(visitor, '50-link-locked', '/p/' + link.token);
    await shot(visitor, '51-link-open', null, async () => {
      await visitor.locator('input[type="password"]').fill('segredo1');
      await visitor.keyboard.press('Enter');
      await visitor.waitForTimeout(5000);
    });
  }
}

const dark = await inside({ viewport: { width: 1440, height: 900 } }, 'dark');
for (const path of ['/home', '/dashboards', ...boards.slice(0, 3).map((b) => '/dashboards/' + b.ulid), ...sections.slice(0, 4)]) await shot(dark, '60-dark' + path.replaceAll('/', '-').slice(0, 40), path);
const phone = await inside({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }, 'light');
for (const path of ['/home', '/dashboards', ...boards.slice(0, 3).map((b) => '/dashboards/' + b.ulid), '/explore', ...sections]) await shot(phone, '70-phone' + path.replaceAll('/', '-').slice(0, 40), path);

// The rest is the summary.
writeFileSync('screens/report.json', JSON.stringify(report, null, 1));
for (const one of report) if (one.wrong.length) console.log(one.name, one.path, one.wrong);
console.log(report.length, 'pictures');
await browser.close();
