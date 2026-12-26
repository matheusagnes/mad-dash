// Takes pictures of what a click on a number opens.
import { chromium } from '@playwright/test';
import { mkdirSync, writeFileSync } from 'node:fs';

const at = 'http://localhost:8300';
mkdirSync('screens', { recursive: true });
const browser = await chromium.launch();
const report = [];

async function open(options, theme, token) {
  const context = await browser.newContext({ locale: 'pt-BR', timezoneId: 'America/Sao_Paulo', ...options });
  await context.addInitScript(([chosen, value]) => {
    localStorage.setItem('md.locale', 'pt-BR');
    localStorage.setItem('md.ui', JSON.stringify({ state: { theme: chosen, sidebarCollapsed: false, locale: 'pt-BR' }, version: 0 }));
    if (value) sessionStorage.setItem('md.session.token', value);
  }, [theme, token]);
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.wrong = [];
  page.on('console', (m) => m.type() === 'error' && page.wrong.push('console: ' + m.text().slice(0, 200)));
  page.on('pageerror', (e) => page.wrong.push('error: ' + String(e).slice(0, 300)));
  page.on('response', async (r) => r.status() >= 400 && page.wrong.push(`${r.status()} ${r.request().method()} ${r.url().replace(at, '').slice(0, 260)} ${(await r.text().catch(() => '')).slice(0, 200)}`));
  return page;
}

async function shot(page, name, act) {
  try {
    if (act) await act();
    await page.waitForTimeout(1200);
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    if (wide > 1) page.wrong.push(`${wide}px wider than the screen`);
  } catch (error) {
    page.wrong.push('failed: ' + String(error).slice(0, 500));
  }
  await page.screenshot({ path: `screens/${name}.png` });
  report.push({ name, focus: await page.evaluate(() => document.activeElement?.outerHTML.slice(0, 160)), wrong: [...new Set(page.wrong)] });
  page.wrong.length = 0;
}

const first = await open({}, 'light');
const answer = await first.request.post(at + '/api/v1/auth/login', { data: { email: 'demo@mad-dash.dev', password: 'mad-dash-demo' } });
const { token } = (await answer.json()).data;
const send = async (method, path, data) => {
  const r = await first.request.fetch(at + '/api/v1' + path, { method, headers: { Authorization: 'Bearer ' + token }, data });
  const text = await r.text();
  if (!r.ok()) report.push({ name: 'api', path: `${method} ${path}`, wrong: [`${r.status()} ${text.slice(0, 500)}`] });
  try { return JSON.parse(text).data; } catch { return null; }
};
const all = await send('GET', '/datasets');
const models = Array.isArray(all) ? all : (all?.items ?? all?.data ?? []);
const model = models.find((one) => one.name.startsWith('Vendas'));
const card = async (name, query, display) =>
  (await send('POST', '/widgets', { name, kind: 'model', datasetUlid: model.ulid, spec: { query, display } }))?.ulid;
const opens = { records: ['order_date', 'customer_name', 'city', 'status', 'total'], by: ['status', { field: 'order_date', bucket: 'month' }], outside: ['filter', 'records', 'by', 'zoom'] };
const cards = [
  await card('Receita por país', { dimensions: ['country'], metrics: ['revenue'] }, { type: 'bar', points: opens }),
  await card('Receita por mês', { dimensions: [{ field: 'order_date', bucket: 'month' }], metrics: ['revenue'] }, { type: 'line', points: opens }),
  await card('Países (descer por níveis)', { dimensions: ['country'], metrics: ['revenue', 'orders'] }, { type: 'table', points: opens, drill: { enabled: true, mode: 'levels', levels: ['city', 'customer_name'] } }),
  await card('Receita e pedidos', { dimensions: [], metrics: ['revenue', 'ticket'] }, { type: 'kpis', points: opens }),
];
const board = await send('POST', '/dashboards', { name: 'Clicar nos números' });
await send('PATCH', '/dashboards/' + board.ulid, {
  layout: { tabs: [], items: cards.map((widget, i) => ({ widget, x: (i % 2) * 6, y: Math.floor(i / 2) * 5, w: 6, h: 5, bindings: { pais: { target: 'field', field: 'country' } } })) },
  filters: [{ key: 'pais', label: 'País', type: 'text' }],
});
await send('POST', `/dashboards/${board.ulid}/publish`);
const link = await send('POST', `/dashboards/${board.ulid}/public-link`, {});

const menu = (page) => page.getByRole('dialog').last();
const openMenu = async (page, i) => {
  const name = /Explorar os números deste cartão|Explore the numbers of this card/;
  const own = page.locator(`[data-widget="${cards[i]}"]`);
  if (await own.getByRole('button', { name }).count()) await own.getByRole('button', { name }).click();
  else if (await own.count()) { await own.getByRole('button', { name: /Mais ações|More actions/ }).first().click(); await page.getByRole('menuitem', { name }).click(); }
  else await page.getByRole('button', { name: /Explorar os números deste cartão|numbers of this card/ }).nth(i).click();
  await menu(page).waitFor();
};
const barAt = async (page) => {
  const box = await page.locator(`[data-widget="${cards[0]}"]`).boundingBox();
  await page.mouse.click(box.x + box.width * 0.42, box.y + box.height * 0.85);
};

for (const [kind, options] of [['desk', { viewport: { width: 1280, height: 860 } }], ['phone', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }]]) {
  for (const theme of ['light', 'dark']) {
    const n = `${kind}-${theme}`;
    const page = await open(options, theme, token);
    const home = () => page.goto(at + '/dashboards/' + board.ulid, { waitUntil: 'networkidle' }).catch(() => {});
    await shot(page, `${n}-0-board`, home);
    await shot(page, `${n}-1-bar-click`, () => barAt(page));
    await shot(page, `${n}-2-choose`, async () => { await home(); await openMenu(page, 0); });
    await shot(page, `${n}-3-menu`, async () => { await menu(page).getByRole('button', { name: /Escolher um ponto|Choose a point/ }).click(); await menu(page).getByRole('button', { name: /^(BR|jan|Jan)/ }).first().click(); });
    await shot(page, `${n}-4-by`, () => menu(page).getByRole('button', { name: /Quebrar por/ }).click());
    await shot(page, `${n}-5-by-done`, () => menu(page).getByRole('button', { name: /Situação/ }).first().click());
    await shot(page, `${n}-6-start`, () => page.getByRole('button', { name: 'Início' }).click());
    await shot(page, `${n}-7-records`, async () => {
      await openMenu(page, 0);
      await menu(page).getByRole('button', { name: /Escolher um ponto|Choose a point/ }).click(); await menu(page).getByRole('button', { name: /^(BR|jan|Jan)/ }).first().click();
      await menu(page).getByRole('button', { name: /Ver os registros|See the records/ }).click();
    });
    await shot(page, `${n}-8-level-1`, () => page.locator('tr.tbl-click td').first().click());
    if (kind === 'desk') await shot(page, `${n}-9-levels`, async () => { await home(); await page.locator('tr.tbl-click td').first().click(); await page.waitForTimeout(1500); await page.locator('tr.tbl-click td').first().click(); });
    await shot(page, `${n}-a-xray`, async () => {
      await home();
      await openMenu(page, 0);
      await menu(page).getByRole('button', { name: /Escolher um ponto|Choose a point/ }).click(); await menu(page).getByRole('button', { name: /^(BR|jan|Jan)/ }).first().click();
      await menu(page).getByRole('button', { name: /Raio-x/ }).click();
      await page.waitForTimeout(2500);
    });
    await shot(page, `${n}-b-rest`, async () => {
      await home();
      await openMenu(page, 0);
      await menu(page).getByRole('button', { name: /Escolher um ponto|Choose a point/ }).click(); await menu(page).getByRole('button', { name: /^(BR|jan|Jan)/ }).first().click();
      await menu(page).getByRole('button', { name: /resto/ }).click();
      await menu(page).getByRole('button', { name: /Situação/ }).first().click();
    });
    await shot(page, `${n}-c-filter`, async () => {
      await home();
      await openMenu(page, 0);
      await menu(page).getByRole('button', { name: /Escolher um ponto|Choose a point/ }).click(); await menu(page).getByRole('button', { name: /^(BR|jan|Jan)/ }).first().click();
      await menu(page).getByRole('button', { name: /Filtrar o painel/ }).click();
    });
    if (kind === 'desk') {
      await shot(page, `${n}-d-explore`, async () => {
        await home();
        await openMenu(page, 1);
        await menu(page).getByRole('button', { name: /Escolher um ponto|Choose a point/ }).click(); await menu(page).getByRole('button', { name: /^(BR|jan|Jan)/ }).first().click();
        await menu(page).getByRole('button', { name: /Abrir na exploração/ }).click();
        await page.waitForTimeout(3000);
      });
      await shot(page, `${n}-e-editor`, async () => {
        await page.goto(at + '/widgets/' + cards[2] + '/edit', { waitUntil: 'networkidle' }).catch(() => {});
        await page.getByRole('tab', { name: /Intera/ }).click();
      });
    }
    await page.context().close();

    const visitor = await open(options, theme);
    await shot(visitor, `${n}-v0-link`, () => visitor.goto(at + '/p/' + link.token, { waitUntil: 'networkidle' }).catch(() => {}));
    await shot(visitor, `${n}-v1-menu`, async () => { await openMenu(visitor, 0); await menu(visitor).getByRole('button', { name: /Escolher um ponto|Choose a point/ }).click(); await menu(visitor).getByRole('button', { name: /^(BR|jan|Jan)/ }).first().click(); });
    await shot(visitor, `${n}-v2-records`, () => menu(visitor).getByRole('button', { name: /Ver os registros|See the records/ }).click());
    await visitor.context().close();
  }
}

// Only with the keyboard.
const keys = await open({ viewport: { width: 1280, height: 860 } }, 'light', token);
await shot(keys, 'keys-1', async () => {
  await keys.goto(at + '/dashboards/' + board.ulid, { waitUntil: 'networkidle' }).catch(() => {});
  await keys.getByRole('button', { name: 'Explorar os números deste cartão' }).first().focus();
  await keys.keyboard.press('Enter');
});
await shot(keys, 'keys-2', async () => { await keys.keyboard.press('ArrowUp'); await keys.keyboard.press('Enter'); await keys.waitForTimeout(400); await keys.keyboard.press('ArrowDown'); await keys.keyboard.press('Enter'); });
await shot(keys, 'keys-3-escape', () => keys.keyboard.press('Escape'));

writeFileSync('screens/report.json', JSON.stringify(report, null, 1));
for (const one of report) if (one.wrong.length) console.log(one.name, one.path ?? '', one.wrong);
console.log(report.length, 'pictures');
await browser.close();
