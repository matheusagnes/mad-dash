// Takes pictures of the pages that put content in order.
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
const cards = [
  await card('Receita por país', { dimensions: ['country'], metrics: ['revenue'] }, { type: 'bar' }),
  await card('Receita por mês', { dimensions: [{ field: 'order_date', bucket: 'month' }], metrics: ['revenue'] }, { type: 'line' }),
  await card('Receita e pedidos', { dimensions: [], metrics: ['revenue', 'ticket'] }, { type: 'kpis' }),
  await card('Pedidos por cidade', { dimensions: ['city'], metrics: ['orders'] }, { type: 'table' }),
];
const folder = async (name, more = {}) => (await send('POST', '/collections', { name, color: 'blue', ...more }))?.ulid;
const sales = await folder('Vendas', { official: true });
const south = await folder('Região Sul', { parentUlid: sales, color: 'teal' });
await folder('Lojas de Curitiba', { parentUlid: south, color: 'amber' });
const board_ = await folder('Diretoria', { color: 'violet' });
await send('PUT', `/collections/${board_}/access`, { restricted: true });
await send('POST', '/collections/mine', {});
const board = await send('POST', '/dashboards', { name: 'Resumo de vendas', collectionUlid: sales });
const t1 = 'aaaaaaaa', t2 = 'bbbbbbbb';
await send('PATCH', '/dashboards/' + board.ulid, {
  layout: { tabs: [{ id: t1, title: 'Geral' }, { id: t2, title: 'Detalhes' }], items: cards.slice(0, 3).map((widget, i) => ({ widget, tabId: t1, x: (i % 2) * 6, y: Math.floor(i / 2) * 5, w: 6, h: 5 })) },
});
await send('POST', `/dashboards/${board.ulid}/publish`);
const secret = await send('POST', '/dashboards', { name: 'Metas da diretoria', collectionUlid: board_ });
await send('POST', '/collections/move', { items: cards.map((ulid) => ({ type: 'widget', ulid })), collectionUlid: sales });
const link = await send('POST', `/dashboards/${board.ulid}/public-link`, {});
const dialog = (page) => page.getByRole('dialog').last();
writeFileSync('new.csv', 'dia,cidade,total\n2026-01-01,Curitiba,10\n2026-01-02,Recife,20\n');
writeFileSync('more.csv', 'dia,total,cidade\n2026-01-03,30,Manaus\n');
writeFileSync('other.csv', 'dia,loja,total\n2026-01-03,Centro,30\n');

for (const [kind, options] of [['desk', { viewport: { width: 1500, height: 900 } }], ['phone', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }]]) {
  for (const theme of ['light', 'dark']) {
    const n = `${kind}-${theme}`;
    const page = await open(options, theme, token);
    const go = (path) => page.goto(at + path, { waitUntil: 'networkidle' }).catch(() => {});
    await shot(page, `${n}-0-collections`, () => go('/colecoes'));
    await shot(page, `${n}-1-folder`, () => go('/colecoes/' + sales));
    await shot(page, `${n}-2-chosen`, () => page.getByRole('checkbox', { name: 'Escolher todos' }).click());
    await shot(page, `${n}-3-move`, () => page.getByRole('button', { name: 'Mover…' }).first().click());
    await shot(page, `${n}-4-opens`, async () => {
      await go('/colecoes/' + board_);
      await page.getByRole('checkbox', { name: 'Escolher todos' }).click();
      await page.getByRole('button', { name: 'Mover…' }).first().click();
      await dialog(page).getByRole('radio', { name: /Região Sul/ }).click();
      await dialog(page).getByRole('button', { name: 'Mover', exact: true }).click();
    });
    await shot(page, `${n}-5-new`, async () => { await go('/colecoes/' + sales); await page.getByRole('button', { name: 'Nova coleção' }).first().click(); });
    await shot(page, `${n}-6-unused`, () => go('/colecoes?unused'));
    await shot(page, `${n}-7-chips`, () => go('/dashboards'));
    await shot(page, `${n}-8-view`, () => go('/dashboards/' + board.ulid));
    await shot(page, `${n}-9-duplicate`, async () => {
      await page.getByRole('button', { name: /Mais ações/ }).first().click();
      await page.getByRole('menuitem', { name: 'Duplicar…' }).click();
    });
    if (kind === 'desk') {
      await shot(page, `${n}-a-edit`, () => go(`/dashboards/${board.ulid}/edit`));
      await shot(page, `${n}-b-tab`, async () => {
        await page.getByRole('button', { name: 'Duplicar aba' }).first().click();
      });
      await shot(page, `${n}-c-section`, async () => {
        await go(`/dashboards/${board.ulid}/edit`);
        await page.getByRole('button', { name: /Texto/ }).first().click();
        await page.getByRole('menuitem', { name: 'Seção pronta' }).click();
      });
      await shot(page, `${n}-d-section`, async () => { await dialog(page).getByRole('radio', { name: /Resumo e gráfico/ }).click(); });
      await shot(page, `${n}-e-fixed`, async () => {
        await go(`/dashboards/${board.ulid}/edit`);
        await page.getByRole('button', { name: 'Largura toda' }).click();
      });
      if (theme === 'dark') await page.getByRole('button', { name: 'Largura toda' }).click();
      await page.waitForTimeout(3000);
    }
    await shot(page, `${n}-f-home`, async () => { await go('/settings/workspace'); await page.getByLabel('Página inicial').scrollIntoViewIfNeeded(); });
    await shot(page, `${n}-g-append`, async () => {
      await go('/connections');
      await page.getByRole('button', { name: 'Enviar planilha' }).first().click();
      await dialog(page).getByLabel('Arquivo CSV ou XLSX').setInputFiles(kind === 'desk' && theme === 'light' ? 'new.csv' : 'more.csv');
      await dialog(page).getByLabel('Nome da tabela').fill('visitas');
      if (kind === 'desk' && theme === 'light') await dialog(page).getByRole('button', { name: 'Enviar', exact: true }).click();
      else await dialog(page).getByLabel('Como importar').selectOption('append');
    });
    await shot(page, `${n}-h-differ`, async () => {
      await go('/connections');
      await page.getByRole('button', { name: 'Enviar planilha' }).first().click();
      await dialog(page).getByLabel('Arquivo CSV ou XLSX').setInputFiles('other.csv');
      await dialog(page).getByLabel('Nome da tabela').fill('visitas');
      await dialog(page).getByLabel('Como importar').selectOption('append');
    });
    await page.context().close();
    const visitor = await open(options, theme);
    await shot(visitor, `${n}-v-link`, () => visitor.goto(at + '/p/' + link.token, { waitUntil: 'networkidle' }).catch(() => {}));
    await visitor.context().close();
  }
}

writeFileSync('screens/report.json', JSON.stringify(report, null, 1));
for (const one of report) if (one.wrong.length) console.log(one.name, one.path ?? '', one.wrong);
console.log(report.length, 'pictures');
await browser.close();
