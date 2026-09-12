// Records real UI against a disposable, loopback-only evaluation instance.
// Creates a new organization; never records or prints the issued credentials.
import { chromium, request, expect } from '@playwright/test';
import { readFile, writeFile, mkdir } from 'node:fs/promises';
import { randomUUID } from 'node:crypto';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import { unzipSync } from 'fflate';

const studio = process.env.TUTORIAL_STUDIO_URL || 'http://127.0.0.1:18742';
const apiUrl = process.env.TUTORIAL_API_URL || 'http://127.0.0.1:18741';
for (const url of [studio, apiUrl]) {
  if (!['127.0.0.1', 'localhost', '[::1]'].includes(new URL(url).hostname))
    throw new Error('Recording requires a disposable loopback instance.');
}
const root = fileURLToPath(new URL('../../', import.meta.url));
const output = path.resolve(process.env.TUTORIAL_OUTPUT || '/tmp/mad-dash-product-tutorials');
await mkdir(output, { recursive: true });
const api = await request.newContext({ baseURL: apiUrl });
const call = async (method, route, options) => {
  const response = await api[method](route, options);
  if (!response.ok()) throw new Error(`${method} ${route}: ${response.status()}`);
  return (await response.json()).data;
};
const session = await call('post', '/api/v1/auth/register', {
  data: {
    name: 'Demonstração',
    organizationName: 'Empresa de exemplo',
    email: `tutorial-${randomUUID()}@example.invalid`,
    password: randomUUID(),
  },
});
const headers = { Authorization: `Bearer ${session.token}` };
const browser = await chromium.launch();
const recordings = [];
let current;
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
async function begin(name, locale) {
  const context = await browser.newContext({
    locale,
    viewport: { width: 1440, height: 1000 },
    recordVideo: { dir: output, size: { width: 1440, height: 1000 } },
  });
  await context.addInitScript(
    ({ token, locale }) => {
      globalThis.sessionStorage.setItem('md.session.token', token);
      globalThis.localStorage.setItem('md.locale', locale);
      globalThis.localStorage.setItem(
        'md.ui',
        JSON.stringify({ state: { theme: 'light', sidebarCollapsed: false, locale }, version: 0 }),
      );
    },
    { token: session.token, locale },
  );
  const page = await context.newPage();
  page.setDefaultTimeout(15000);
  current = { name, context, page, start: Date.now(), cues: [], errors: [] };
  page.on('pageerror', (error) => current?.errors.push(error.message));
  return page;
}
async function cue(pt, en, ms = 2500) {
  current.cues.push({ at: (Date.now() - current.start) / 1000, pt, en });
  await pause(ms);
}
async function end() {
  await pause(1500);
  await current.page.screenshot({ path: path.join(output, `${current.name}.png`) });
  if (current.errors.length) throw new Error(`Page errors: ${current.errors.join(', ')}`);
  const video = current.page.video();
  await current.context.close();
  const source = await video.path();
  recordings.push({ name: current.name, source, cues: current.cues });
  await writeFile(path.join(output, 'recordings.json'), JSON.stringify(recordings, null, 2));
  current = null;
}
try {
  let page = await begin('first-dashboard', 'pt-BR');
  await page.goto(`${studio}/primeiros-passos`);
  await expect(page.getByRole('button', { name: 'Enviar planilha CSV ou XLSX' })).toBeVisible();
  await cue(
    'Comece com uma planilha de vendas. Este exemplo contém apenas dados fictícios.',
    'Start with a sales spreadsheet. This example uses fictional data only.',
  );
  await page.getByRole('button', { name: 'Enviar planilha CSV ou XLSX' }).click();
  await page
    .getByLabel('Arquivo CSV ou XLSX')
    .setInputFiles(path.join(root, 'examples/sales-dashboard/sales.csv'));
  await cue(
    'Confira a prévia: data, valor numérico e situação de cada pedido.',
    'Review the preview: order date, numeric amount and each order’s status.',
    3500,
  );
  await page.getByRole('button', { name: 'Enviar', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Seus dados estão prontos' })).toBeVisible();
  await cue(
    'Continue para Kits de negócio. Os dados já estão disponíveis.',
    'Continue to Business kits. Your imported data is ready.',
  );
  await page.getByRole('button', { name: 'Kits de negócio', exact: true }).click();
  await expect(page.getByLabel('Data da venda')).toBeVisible();
  await page.getByLabel('Data da venda').selectOption('order_date');
  await page.getByLabel('Valor da venda').selectOption('total');
  await page.getByLabel('Canal, vendedor ou categoria').selectOption('seller');
  await cue(
    'Relacione data, valor e vendedor às colunas da planilha.',
    'Map the date, amount and seller to the spreadsheet columns.',
  );
  await page.getByLabel('Filtrar por situação (opcional)').selectOption('status');
  await page.getByLabel('Situação que será incluída').fill('paid');
  await page.getByLabel('Moeda dos valores').selectOption('BRL');
  await page.getByLabel('Nome do dashboard').fill('Vendas da empresa');
  await cue(
    'Inclua somente paid. Exiba os valores em reais, sem converter a moeda.',
    'Include only paid orders. Display BRL amounts without currency conversion.',
    3500,
  );
  await page.getByRole('button', { name: 'Validar mapeamento' }).click();
  await expect(page.getByRole('button', { name: 'Criar dashboard editável' })).toBeEnabled();
  await cue(
    'Revise as definições antes de criar o painel editável.',
    'Review the indicator definitions before creating the editable dashboard.',
  );
  await page.getByRole('button', { name: 'Criar dashboard editável' }).click();
  await expect(page).toHaveURL(/\/dashboards\/[^/]+\/edit$/);
  await expect(page.getByText(/14\.130,00/).first()).toBeVisible();
  await cue(
    'Confira os números: 30 pedidos pagos, R$ 14.130 vendidos e ticket médio de R$ 471.',
    'Check the results: 30 paid orders, BRL 14,130 sales and BRL 471 average order.',
    4000,
  );
  await page.getByRole('button', { name: 'Publicar', exact: true }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await cue(
    'Publicar salva uma versão do painel. Compartilhar externamente é outra ação.',
    'Publishing saves a dashboard version. External sharing is a separate action.',
  );
  await page.getByRole('dialog').getByRole('button', { name: 'Publicar', exact: true }).click();
  await expect(page.getByRole('dialog')).not.toBeVisible();
  await page.goto(page.url().replace(/\/edit$/, ''));
  await expect(page.getByText(/14\.130,00/).first()).toBeVisible();
  await cue(
    'O painel está pronto. Cada análise continua editável e pode ser consultada novamente.',
    'Your dashboard is ready. Each analysis remains editable and can be revisited.',
    3500,
  );
  await end();

  // The integration recording starts with a reviewed, published fixture. Its
  // six source rows include cancelled/pending orders: paid totals A=200, B=100.
  const uploaded = await call('post', '/api/v1/uploads/csv', {
    headers,
    multipart: {
      table: 'customer_sales',
      mode: 'create',
      file: {
        name: 'customer-sales.csv',
        mimeType: 'text/csv',
        buffer: await readFile(
          path.join(root, 'examples/customer-portal/fixtures/customer-sales.csv'),
        ),
      },
    },
  });
  const widget = await call('post', '/api/v1/widgets', {
    headers,
    data: {
      name: 'Paid sales by customer',
      kind: 'sql',
      dataSourceUlid: uploaded.dataSource.ulid,
      spec: {
        sql: "SELECT customer_id AS customer, SUM(total) AS paid_sales FROM customer_sales WHERE customer_id = :customer AND status = 'paid' GROUP BY customer_id",
        params: [{ name: 'customer', type: 'string', kind: 'search', label: 'Customer' }],
        map: {},
        display: { type: 'table' },
      },
    },
  });
  const dashboard = await call('post', '/api/v1/dashboards', {
    headers,
    data: { name: 'Customer sales' },
  });
  await call('patch', `/api/v1/dashboards/${dashboard.ulid}`, {
    headers,
    data: { layout: { tabs: [], items: [{ widget: widget.ulid, x: 0, y: 0, w: 12, h: 5 }] } },
  });
  await call('post', `/api/v1/dashboards/${dashboard.ulid}/publish`, { headers });
  page = await begin('customer-embed-center', 'en');
  await page.goto(`${studio}/settings/integrations`);
  await expect(page.getByLabel('Find dashboard')).toBeVisible();
  await cue(
    'Parta de um painel publicado que filtre cada consulta pelo cliente.',
    'Start with a published dashboard whose queries filter by customer.',
    3500,
  );
  await page.getByLabel('Find dashboard').fill('Customer sales');
  await page.getByLabel('Published dashboard').selectOption(dashboard.ulid);
  await page.getByLabel('Customer parameter').selectOption('customer');
  await page.getByLabel('Customer A', { exact: true }).fill('customer-a');
  await page.getByLabel('Customer B', { exact: true }).fill('customer-b');
  await cue(
    'Use dois clientes conhecidos: A deve retornar 200 e B, 100.',
    'Use two known customers: A should return 200 and B should return 100.',
  );
  await page.getByRole('button', { name: 'Compare customers', exact: true }).click();
  const a = page.frameLocator('iframe[title="Customer A"]');
  const b = page.frameLocator('iframe[title="Customer B"]');
  await expect(a.getByText('customer-a', { exact: true })).toBeVisible();
  await expect(b.getByText('customer-b', { exact: true })).toBeVisible();
  await expect(a.getByText('200', { exact: true })).toBeVisible();
  await expect(b.getByText('100', { exact: true })).toBeVisible();
  await expect(a.getByText('customer-b', { exact: true })).toHaveCount(0);
  await expect(b.getByText('customer-a', { exact: true })).toHaveCount(0);
  await cue(
    'Confira os resultados reais. Declarar um parâmetro sem usá-lo na consulta não isola dados.',
    'Check the actual results. Declaring a parameter without using it in the query does not isolate rows.',
    4500,
  );
  await page.getByRole('combobox', { name: 'Theme', exact: true }).selectOption('dark');
  await expect(a.locator('html')).toHaveAttribute('data-theme', 'dark');
  await cue(
    'Ajuste a aparência e baixe o exemplo completo de backend e React.',
    'Adjust the appearance and download the complete backend and React example.',
  );
  await page.getByText('Complete example: backend + React', { exact: true }).click();
  const downloading = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Download integration starter' }).click();
  const download = await downloading;
  const zipPath = path.join(output, 'customer-portal.zip');
  await download.saveAs(zipPath);
  const files = unzipSync(await readFile(zipPath));
  const portal = path.join(output, 'portal');
  await mkdir(portal, { recursive: true });
  for (const [name, value] of Object.entries(files)) {
    const destination = path.resolve(portal, name);
    if (!destination.startsWith(portal + path.sep)) throw new Error('Invalid archive path');
    await mkdir(path.dirname(destination), { recursive: true });
    await writeFile(destination, value);
  }
  await writeFile(
    path.join(portal, '.env'),
    `MAD_DASH_API_TOKEN=${session.token}\nMAD_DASH_API_URL=${apiUrl}\n`,
    { mode: 0o600 },
  );
  await cue(
    'O arquivo inclui o SDK e a configuração. A credencial deve ficar somente no backend.',
    'The archive includes the SDK and configuration. Keep the credential only on the backend.',
    3500,
  );
  await end();
  console.log(`Recordings and local portal prepared in ${output}. No credentials printed.`);
} catch (error) {
  if (current) {
    await current.page.screenshot({
      path: path.join(output, 'recording-failure.png'),
      fullPage: true,
    });
    await writeFile(
      path.join(output, 'recording-failure.txt'),
      await current.page.locator('body').innerText(),
    );
    await current.context.close();
  }
  throw error;
} finally {
  await browser.close();
  await api.dispose();
}
