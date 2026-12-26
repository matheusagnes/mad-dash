// Opens every page of the studio in five ways, and writes down what is wrong in each one.
import AxeBuilder from '@axe-core/playwright';
import { chromium } from '@playwright/test';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';

const at = 'http://127.0.0.1:8300';
const out = 'sweep';
mkdirSync(out, { recursive: true });
const browser = await chromium.launch();
const report = [];
const lines = {}; // the text of each page, by language
const WAYS = {
  'pt-desk-light': { locale: 'pt-BR', theme: 'light', keys: true, axe: true },
  'en-desk-dark': { locale: 'en', theme: 'dark', axe: true },
  'pt-phone-dark': { locale: 'pt-BR', theme: 'dark', phone: true, axe: true, opens: true },
  'pt-desk-empty': { locale: 'pt-BR', theme: 'light', empty: true, keys: true },
  'en-phone-empty': { locale: 'en', theme: 'light', empty: true, phone: true },
};

const api = await browser.newContext();
async function send(token, method, path, data) {
  const r = await api.request.fetch(at + '/api/v1' + path, { method, headers: token ? { Authorization: `Bearer ${token}` } : {}, data });
  const text = await r.text();
  if (!r.ok()) report.push({ way: 'api', name: `${method} ${path}`, wrong: [`${r.status()} ${text.slice(0, 200)}`] });
  try { return JSON.parse(text).data; } catch { return null; }
}
const demo = (await send(null, 'POST', '/auth/login', { email: 'demo@mad-dash.dev', password: 'mad-dash-demo' })).token;
const nobody = (await send(null, 'POST', '/auth/register', {
  name: 'Sweep', email: 'sweep@example.test', password: 'Sweep-review-2026!', password_confirmation: 'Sweep-review-2026!', organizationName: 'Empty business',
})).token;

const listOf = (found) => (Array.isArray(found) ? found : (found?.items ?? found?.data ?? []));
const list = async (path) => listOf(await send(demo, 'GET', path));
const boards = await list('/dashboards');
const cards = await list('/widgets');
const models = await list('/datasets');
const sources = await list('/datasources');
const customers = await list('/customers');
const goals = await list('/goals');
const templates = await list('/templates');
const tables = sources[0] ? await list(`/browse/tables?datasource=${sources[0].ulid}`) : [];
const one = (all, before, after = '') => (all[0]?.ulid ? [`${before}/${all[0].ulid}${after}`] : []);

const PLAIN = ['/home', '/getting-started', '/search', '/search?q=sales', '/collections', '/dashboards', '/customers', '/customers/overview', '/customers/templates',
  '/widgets', '/widgets/new', '/browse', '/data', '/dictionary', '/library', '/metrics', '/metrics/compare', '/models', '/models/new', '/studies', '/glossary',
  '/goals', '/connections', '/connections/new', '/connectors', '/connectors/new', '/connectors/new?service=file', '/timelines', '/tools', '/trash', '/lineage', '/explore', '/kits',
  '/lake', '/lake/new', '/lake/people', '/operations', '/operations/details', '/operations/content', '/operations/work', '/operations/runtime', '/connect', '/tv', '/nothing-here'];
const FULL = [...boards.slice(0, 6).map((b) => `/dashboards/${b.ulid}`), ...one(boards, '/dashboards', '/edit'), ...one(boards, '/dashboards', '/versions'), ...(boards[1] ? [`/tv?d=${boards[0].ulid},${boards[1].ulid}&turn=60`] : []),
  ...one(cards, '/widgets'), ...one(cards, '/widgets', '/edit'), ...one(cards, '/widgets', '/versions'), ...one(models, '/models'), ...one(models, '/models', '/versions'),
  ...one(sources, '/connections'), ...one(customers, '/customers'), ...(sources[0] ? [`/dictionary?datasource=${sources[0].ulid}&table=${tables[0]?.name ?? 'orders'}`] : []),
  ...(models[0] ? [`/explore?model=${models[0].ulid}`] : []), ...(cards[1] ? [`/widgets/${cards[1].ulid}`, `/widgets/${cards[1].ulid}/edit`] : []), ...one(goals, '/goals'), ...one(templates, '/customers/templates')];
const OUTSIDE = ['/login', '/register', '/forgot-password', '/reset-password?token=x&email=a@example.test', '/invitations/none', '/p/none', '/connect-account/none', '/demo'];

const shared = [];
for (const { ulid } of boards.slice(0, 4)) {
  const link = await send(demo, 'POST', `/dashboards/${ulid}/public-link`, {});
  const minted = await send(demo, 'POST', `/dashboards/${ulid}/embed-token`, { ttl: 3600 });
  if (link && minted) shared.push({ ulid, link: link.token, token: minted.token });
}

async function open(way, token) {
  const context = await browser.newContext({
    locale: way.locale, timezoneId: 'America/Sao_Paulo', colorScheme: way.theme, reducedMotion: 'reduce',
    ...(way.phone ? { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true } : { viewport: { width: 1440, height: 900 } }),
  });
  await context.addInitScript(({ locale, theme, token }) => {
    if (token) sessionStorage.setItem('md.session.token', token);
    localStorage.setItem('md.locale', locale);
    localStorage.setItem('md.ui', JSON.stringify({ state: { theme, sidebarCollapsed: false, locale }, version: 0 }));
  }, { ...way, token });
  const page = await context.newPage();
  page.wrong = [];
  page.way = way;
  page.on('console', (m) => m.type() === 'error' && !m.text().startsWith('Failed to load resource') && page.wrong.push('console: ' + m.text().slice(0, 300)));
  page.on('pageerror', (e) => page.wrong.push('crash: ' + String(e.stack ?? e).slice(0, 400)));
  page.on('response', (r) => r.status() >= 400 && page.wrong.push(`${r.status()} ${r.request().method()} ${r.url().replace(at, '').slice(0, 160)}`));
  page.on('dialog', (d) => { page.wrong.push('asks with a window of the browser: ' + d.message().slice(0, 80)); void d.dismiss(); });
  return page;
}

const go = async (page, path) => {
  if (path.startsWith('/embed-demo')) return embedded(page, path);
  await page.goto(at + path, { waitUntil: 'networkidle', timeout: 20_000 }).catch(() => page.wrong.push('never quiet'));
  await page.waitForTimeout(400);
};

/** What a person would see that is wrong, from inside of the page. */
const look = () => {
  const wrong = [];
  const seen = (e) => { const r = e.getBoundingClientRect(); const s = getComputedStyle(e); return e.checkVisibility() && r.width > 1 && r.height > 1 && s.visibility !== 'hidden' && Number(s.opacity) > 0; };
  const text = document.body.innerText;
  if (text.trim().length < 20) wrong.push('blank page');
  for (const bad of [/Unexpected Application Error/i, /\bundefined\b/, /\bNaN\b/, /\[object Object\]/, /Invalid Date/, /\{\{\w+\}\}/]) {
    const found = bad.exec(text);
    if (found) wrong.push(`shows "${text.slice(Math.max(0, found.index - 40), found.index + 50).replaceAll('\n', ' ')}"`);
  }
  for (const line of new Set(text.split('\n'))) if (/^[a-z][A-Za-z]+([.:][a-zA-Z_]+){1,5}$/.test(line.trim()) && !/\.(com|dev|csv|json|test|example|md|js)$/.test(line)) wrong.push('key of a text? ' + line.trim().slice(0, 80));
  const wide = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  if (wide > 1) wrong.push(`${wide}px wider than the screen`);
  const where = (e) => `<${e.tagName.toLowerCase()} ${String(e.className?.baseVal ?? e.className).slice(0, 50)}> "${(e.innerText ?? '').trim().slice(0, 50).replaceAll('\n', ' ')}"`;
  const main = document.getElementById('main-content') ?? document.body;
  const box = main.getBoundingClientRect();
  if (main.scrollWidth - main.clientWidth > 2) wrong.push(`the content scrolls ${main.scrollWidth - main.clientWidth}px to the side`);
  let cut = 0;
  for (const e of main.querySelectorAll('h1, h2, h3, h4, p, span, button, a, label, th, td, dt, dd, option, legend')) {
    if (cut > 8 || !seen(e) || !e.innerText?.trim()) continue;
    const s = getComputedStyle(e);
    const isLeaf = [...e.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
    if (!isLeaf || e.closest('.sr-only, [aria-hidden="true"], svg, canvas')) continue;
    if (['hidden', 'clip'].includes(s.overflowX) && s.textOverflow !== 'ellipsis' && s.webkitLineClamp === 'none' && e.scrollWidth - e.clientWidth > 2) { cut++; wrong.push('cut: ' + where(e)); }
    if (s.textOverflow === 'ellipsis' && e.scrollWidth - e.clientWidth > 2 && /^(BUTTON|H1|H2|LABEL|TH)$/.test(e.tagName) && !e.title && !e.closest('[title]')) { cut++; wrong.push('shortened, without a title: ' + where(e)); }
    // It goes over the edge of what is around, where nothing scrolls.
    const r = e.getBoundingClientRect();
    if (r.right > box.right + 2) {
      let up = e.parentElement; let scrolls = false;
      while (up && up !== main) { if (['auto', 'scroll', 'hidden', 'clip'].includes(getComputedStyle(up).overflowX)) scrolls = true; up = up.parentElement; }
      if (!scrolls) { cut++; wrong.push('goes out of the page: ' + where(e)); }
    }
  }
  if (!document.querySelector('h1')) wrong.push('no h1');
  for (const e of document.querySelectorAll('button, a[href], input:not([type=hidden]), select, textarea')) {
    if (!seen(e) || e.closest('[aria-hidden="true"]')) continue;
    const name = e.getAttribute('aria-label') || e.getAttribute('aria-labelledby') || e.innerText?.trim() || e.textContent?.trim() || e.title || e.labels?.[0]?.textContent || e.placeholder || e.querySelector('img[alt]')?.alt;
    if (!name) wrong.push('no name: ' + e.outerHTML.slice(0, 120));
  }
  return { wrong, lines: [...new Set(text.split('\n').map((l) => l.trim()).filter((l) => l.split(/\s+/).length > 2))] };
};

/** Goes over the page with Tab: the focus has to be seen, and never get lost. */
async function tabs(page) {
  await inside(page).evaluate(() => { document.activeElement?.blur?.(); });
  if (page.inner) await page.locator('iframe').focus();
  let lost = 0;
  const told = new Set();
  for (let i = 0; i < 40; i++) {
    await page.keyboard.press('Tab');
    const now = await inside(page).evaluate(() => {
      const e = document.activeElement;
      if (!e || e === document.body) return null;
      if (e.tagName === 'IFRAME') return { ok: true };
      const r = e.getBoundingClientRect();
      const s = getComputedStyle(e);
      const around = [e, e.parentElement, e.nextElementSibling].filter(Boolean).map((one) => getComputedStyle(one));
      const ring = around.some((c) => (c.outlineStyle !== 'none' && parseFloat(c.outlineWidth) > 0) || c.boxShadow !== 'none') || e.closest('.cm-editor') !== null;
      return { ok: ring && r.width > 0 && r.height > 0 && s.visibility !== 'hidden', ring, w: r.width, what: `${e.type ?? ''} ${e.getAttribute('aria-label') ?? ''} ${e.outerHTML.slice(0, 140)}` };
    });
    if (!now) { if (++lost > 1) break; continue; }
    if (!now.ok && !told.has(now.what)) { told.add(now.what); page.wrong.push(`focus ${now.ring ? 'on something without a size' : 'that is not seen'}: ${now.what}`); }
    if (told.size > 4) break;
  }
}

const inside = (page) => page.inner ?? page;
async function embedded(page, path) {
  await page.goto(at + path, { waitUntil: 'networkidle', timeout: 20_000 }).catch(() => page.wrong.push('never quiet'));
  await page.locator('select[name="locale"]').selectOption(page.way.locale);
  await page.getByRole('button', { name: 'Mount', exact: true }).click();
  await page.waitForTimeout(3000);
  page.inner = page.frames().find((frame) => frame.url().includes('/embed.html'));
  if (!page.inner) page.wrong.push('the frame did not open');
}

const RISKY = /exclu|apag|remov|delet|sair|sign out|revog|revoke|desativ|imprim|print|baixar|download|exportar|tela cheia|fullscreen/i;
/** Each button that opens something: the focus goes in, Escape closes it, and the focus comes back. */
async function opens(page, path) {
  const wanted = await inside(page).evaluate(() => {
    const main = document.getElementById('main-content') ?? document.body;
    return [...main.querySelectorAll('button')].map((e, i) => ({ i, name: (e.getAttribute('aria-label') || e.innerText || e.title || '').trim().slice(0, 60), popup: e.getAttribute('aria-haspopup'), off: e.disabled || !e.checkVisibility(), kind: e.type }));
  });
  const names = new Set();
  let tried = 0;
  for (const { i, name, popup, off, kind } of wanted) {
    if (off || !name || names.has(name) || RISKY.test(name) || kind === 'submit' || tried >= 14) continue;
    names.add(name);
    tried++;
    try {
      const at = await inside(page).evaluate(({ i, name }) => {
        const all = [...(document.getElementById('main-content') ?? document.body).querySelectorAll('button')];
        const is = (e) => (e?.getAttribute('aria-label') || e?.innerText || e?.title || '').trim().slice(0, 60) === name;
        return is(all[i]) ? i : all.findIndex(is);
      }, { i, name });
      if (at < 0) continue;
      const button = inside(page).locator('#main-content button, body:not(:has(#main-content)) button').nth(at);
      await button.focus({ timeout: 1500 });
      await page.keyboard.press('Enter');
      await page.waitForTimeout(350);
      const layer = inside(page).locator('[role=dialog]:visible, [role=alertdialog]:visible, [role=menu]:visible, [role=listbox]:visible');
      if ((await layer.count()) === 0) {
        if (popup) page.wrong.push(`Enter on "${name}" opens nothing`);
      } else {
        const isInside = await inside(page).evaluate(() => !!document.activeElement?.closest('[role=dialog], [role=alertdialog], [role=menu], [role=listbox], [popover]') || document.activeElement?.getAttribute('aria-expanded') === 'true');
        if (!isInside) page.wrong.push(`"${name}" opens without taking the focus`);
        const said = await inside(page).evaluate(look);
        for (const w of said.wrong) if (!/^no h1/.test(w) && !page.before.has(w)) page.wrong.push(`in what "${name}" opens: ${w}`);
        await page.keyboard.press('Escape');
        await page.waitForTimeout(400);
        if ((await layer.count()) > 0) page.wrong.push(`Escape does not close what "${name}" opens`);
        else {
          const back = await inside(page).evaluate(() => { const e = document.activeElement; return e === document.body ? 'nowhere' : (e.getAttribute('aria-label') || e.innerText || e.title || e.tagName).trim().slice(0, 60); });
          if (back !== name) page.wrong.push(`after "${name}" and Escape the focus is in ${JSON.stringify(back)}`);
        }
      }
    } catch (error) {
      page.wrong.push(`"${name}": ${String(error).split('\n')[0].slice(0, 160)}`);
    }
    await go(page, path);
  }
}

async function visit(way, name, page, path) {
  page.wrong = [];
  const file = `${name}--${path.replaceAll(/[^a-z0-9]+/gi, '-').replaceAll(/^-|-$/g, '').slice(0, 60)}`;
  try {
    await go(page, path);
    const said = await inside(page).evaluate(look);
    page.wrong.push(...said.wrong);
    page.before = new Set(said.wrong);
    ((lines[path] ??= {})[way.locale] ??= new Set());
    for (const line of said.lines) lines[path][way.locale].add(line);
    await page.screenshot({ path: `${out}/${file}.jpg`, type: 'jpeg', quality: 60 });
    if (way.axe) {
      const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
      for (const v of violations) page.wrong.push(`axe ${v.id} ×${v.nodes.length}: ${v.nodes[0].html.slice(0, 160)} ${(v.nodes[0].any[0]?.message ?? '').slice(0, 140)}`);
    }
    if (way.keys) {
      await tabs(page);
      await opens(page, path);
    } else if (way.opens) await opens(page, path);
  } catch (error) {
    page.wrong.push('failed: ' + String(error).slice(0, 300));
  }
  report.push({ way: name, name: path, file, wrong: [...new Set(page.wrong)] });
}

for (const [name, way] of Object.entries(WAYS)) {
  const token = way.empty ? nobody : demo;
  const first = await open(way, token);
  await go(first, '/settings');
  const settings = await first.evaluate(() => [...new Set([...document.querySelectorAll('a[href^="/settings"]')].map((a) => a.getAttribute('href')))]);
  await first.context().close();
  const paths = [...PLAIN, ...(way.empty ? [] : FULL), '/settings', ...settings];
  // Some at a time, each in a window of its own.
  await Promise.all([0, 1].map(async () => {
    const page = await open(way, token);
    for (let path = paths.shift(); path; path = paths.shift()) await visit(way, name, page, path);
    await page.context().close();
  }));
  const visitor = await open(way, null);
  if (!way.empty) for (const path of OUTSIDE) await visit({ ...way, keys: false }, name, visitor, path);
  if (!way.empty) for (const { ulid, link, token: pass } of shared) {
    visitor.inner = null;
    await visit(way, name, visitor, `/p/${link}?lang=${way.locale}`);
    await visit(way, name, visitor, `/embed-demo.html?dash=${ulid}&token=${encodeURIComponent(pass)}`);
    visitor.inner = null;
  }
  await visitor.context().close();
  console.log(name, 'done');
}

// A line that is the same in both languages, and that reads as English.
const english = JSON.parse(readFileSync('src/app/i18n/en.json', 'utf8'));
const texts = new Set();
(function walk(o) { for (const v of Object.values(o)) typeof v === 'string' ? texts.add(v) : walk(v); })(english);
for (const [path, by] of Object.entries(lines)) {
  const same = [...(by['pt-BR'] ?? [])].filter((line) => texts.has(line) || (by.en?.has(line) && /\b(the|of|and|with|is|are|your|this|to|by)\b/i.test(line)));
  if (same.length) report.push({ way: 'language', name: path, wrong: same.slice(0, 12) });
}

// What a browser says before it lets the studio be installed.
{
  const page = await open(WAYS['pt-phone-dark'], demo);
  await go(page, '/home');
  const devtools = await page.context().newCDPSession(page);
  const { installabilityErrors } = await devtools.send('Page.getInstallabilityErrors');
  const manifest = await devtools.send('Page.getAppManifest');
  page.wrong.push(...installabilityErrors.filter((e) => e.errorId !== 'in-incognito').map((e) => 'cannot be installed: ' + JSON.stringify(e)), ...manifest.errors.map((e) => 'manifest: ' + e.message));
  const written = manifest.data ? JSON.parse(manifest.data) : (page.wrong.push('no manifest'), {});
  for (const icon of written.icons ?? []) { const r = await page.request.get(new URL(icon.src, at).href); if (!r.ok()) page.wrong.push(`${r.status()} ${icon.src}`); }
  report.push({ way: 'installed', name: '/home', wrong: page.wrong });
  await page.context().close();
}

writeFileSync(`${out}/report.json`, JSON.stringify(report, null, 1));
// Pictures side by side, to look at many at once.
const sheet = await browser.newPage({ viewport: { width: 1800, height: 1000 } });
for (const name of Object.keys(WAYS)) {
  const all = report.filter((r) => r.way === name && r.file);
  const per = WAYS[name].phone ? 18 : 12;
  for (let i = 0; i < all.length; i += per) {
    const cells = all.slice(i, i + per).map((r) => {
      let data = ''; try { data = readFileSync(`${out}/${r.file}.jpg`).toString('base64'); } catch {}
      return `<figure style="margin:0;width:${WAYS[name].phone ? 192 : 440}px"><figcaption style="font:12px sans-serif">${r.name.slice(0, 60)}</figcaption><img style="width:100%" src="data:image/jpeg;base64,${data}"></figure>`;
    }).join('');
    await sheet.setContent(`<div style="display:flex;flex-wrap:wrap;gap:8px">${cells}</div>`);
    await sheet.screenshot({ path: `${out}/sheet-${name}-${String(i / per).padStart(2, '0')}.jpg`, type: 'jpeg', quality: 75, fullPage: true });
  }
}
for (const r of report) if (r.wrong.length) { console.log(`\n## ${r.way} ${r.name}`); for (const w of r.wrong) console.log('- ' + w.replaceAll('\n', ' ')); }
console.log(`\n${report.length} visits, ${report.filter((r) => r.wrong.length).length} with something to look at`);
await browser.close();
