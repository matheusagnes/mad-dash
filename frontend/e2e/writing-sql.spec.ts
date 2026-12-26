/** A question becomes SQL, the SQL reads a model by a name, and its result is explored. */
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('a question is converted to SQL, changed with help, and its result is explored', async ({
  page,
  request,
}, testInfo) => {
  const api = `${process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773'}/api/v1`;
  const login = await request.post(`${api}/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  const { token } = (await login.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  const get = async (path: string) =>
    (await (await request.get(api + path, { headers })).json()).data;
  const made: string[] = [];
  const post = async (path: string, data: object) => {
    const response = await request.post(api + path, { headers, data });
    expect(response.ok(), await response.text()).toBe(true);
    const { ulid } = (await response.json()).data;
    made.unshift(`${path}/${ulid}`);
    return ulid as string;
  };
  const shot = (name: string) =>
    page.screenshot({ animations: 'disabled', path: testInfo.outputPath(`${name}.png`) });
  const clean = async () =>
    expect(
      (
        await new AxeBuilder({ page })
          .exclude('.monaco-editor')
          .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
          .analyze()
      ).violations,
    ).toEqual([]);
  const fits = async () =>
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
  await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
  await page.setViewportSize({ width: 1440, height: 1000 });

  try {
    page.setDefaultTimeout(10_000);
    const [source] = await get('/datasources');
    const field = (name: string, type: string) => ({
      name,
      label: name,
      type,
      table: 'o',
      column: name,
    });
    await post('/datasets', {
      name: 'Pedidos da loja',
      dataSourceUlid: source.ulid,
      definition: {
        version: 1,
        primary: 'o',
        tables: [{ alias: 'o', name: 'orders' }],
        joins: [],
        fields: [field('seller', 'string'), field('total', 'number')],
        metrics: [{ name: 'revenue', label: 'Receita', agg: 'sum', field: 'total' }],
      },
    });
    await post('/snippets', {
      name: 'Contar linhas',
      sql: 'SELECT count(*) AS linhas FROM :tabela',
      params: [{ name: 'tabela', kind: 'table', label: 'Tabela' }],
    });

    await page.goto(`/explore?datasource=${source.ulid}&table=orders`);
    await page.getByRole('button', { name: 'Agrupar', exact: true }).click();
    await page.getByRole('combobox', { name: /Campo|Agrupar/ }).click();
    await page.getByRole('option', { name: 'Seller', exact: true }).click();
    await page.getByRole('button', { name: 'Aplicar' }).click();
    const result = page.getByRole('region', { name: 'Resultado' });
    await expect(result).toContainText('Ana');
    await page.getByRole('button', { name: 'Ver SQL' }).click();
    const dialog = page.getByRole('dialog', { name: 'SQL desta pergunta' });
    await expect(dialog).toContainText(/from\s+"orders"/i);
    await shot('question-sql');
    await clean();
    await page.setViewportSize({ width: 390, height: 844 });
    await fits();
    await shot('question-sql-mobile');
    await page.setViewportSize({ width: 1440, height: 1000 });
    await dialog.getByRole('button', { name: 'Converter em análise SQL' }).click();

    await page.getByRole('tab', { name: 'SQL', exact: true }).click();
    const editor = page.locator('.view-lines').first();
    await expect(editor).toContainText('orders');

    // What a model gives is a table with a name.
    await page.getByRole('button', { name: 'Adicionar modelo ou análise' }).click();
    await expect(page.getByRole('option', { name: 'Pedidos da loja' })).toBeVisible();
    await shot('reads-list');
    await page.getByRole('option', { name: 'Pedidos da loja' }).click();
    await write(
      page,
      'SELECT seller, sum(total) AS soma, count(*) FROM :pedidos_da_loja GROUP BY seller',
    );
    await page.getByRole('button', { name: /^Executar/ }).click();
    await expect(page.getByText(/Para explorar count/)).toBeVisible();
    await shot('sql-reads');
    await clean();

    // The assistant only suggests.
    await page.route('**/datasources/*/draft', (route) =>
      route.fulfill({
        json: {
          data: {
            sql: 'SELECT seller, sum(total) AS soma\nFROM :pedidos_da_loja\nGROUP BY seller',
          },
        },
      }),
    );
    await page.getByRole('button', { name: 'Escrever com o assistente' }).click();
    const assistant = page.getByRole('dialog', { name: 'SQL com o assistente' });
    await assistant.getByRole('textbox').fill('tire a contagem');
    await assistant.getByRole('button', { name: 'Escrever', exact: true }).click();
    await expect(assistant.getByRole('region', { name: 'O que muda' })).toBeVisible();
    await expect(editor).toContainText('count(*)');
    await shot('assistant-diff');
    await clean();
    await page.setViewportSize({ width: 390, height: 844 });
    await fits();
    await shot('assistant-diff-mobile');
    await page.setViewportSize({ width: 1440, height: 1000 });
    await assistant.getByRole('button', { name: 'Usar este SQL' }).click();
    await expect(editor).not.toContainText('count(*)');
    await page.getByRole('button', { name: /^Executar/ }).click();
    await expect(page.getByText(/Para explorar count/)).toHaveCount(0);

    await page.getByRole('textbox', { name: 'Nome da análise' }).fill('Soma por vendedor');
    await page.getByRole('button', { name: 'Salvar', exact: true }).click();
    await page.getByRole('link', { name: 'Explorar resultado' }).click();
    await expect(result).toContainText('Ana');
    await page.getByRole('button', { name: 'Resumir', exact: true }).click();
    await page.getByRole('combobox', { name: 'Resumir', exact: true }).click();
    await page.getByRole('option', { name: /^soma$/i }).click();
    await page.getByRole('button', { name: 'Aplicar' }).click();
    await expect(result).toContainText('19.200');
    await shot('sql-explored');

    // A snippet asks for the table.
    await page.goto(`/widgets/new?kind=sql&datasource=${source.ulid}`);
    await page.getByRole('tab', { name: 'SQL', exact: true }).click();
    await page.getByRole('button', { name: 'Snippets' }).click();
    await page
      .getByRole('button', { name: /Inserir Contar linhas|Contar linhas/ })
      .first()
      .click();
    const names = page.getByRole('dialog', { name: 'Usar Contar linhas' });
    await names.getByRole('combobox', { name: 'Tabela' }).click();
    await page.getByRole('option', { name: 'orders', exact: true }).click();
    await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
    await shot('snippet-names-dark');
    await names.getByRole('button', { name: 'Inserir' }).click();
    await expect(editor).toContainText('FROM "orders"');
    await shot('sql-dark');
  } finally {
    const cards = (await get('/widgets?perPage=100')) as Array<{ name: string; ulid: string }>;
    for (const { name, ulid } of cards)
      if (name === 'Soma por vendedor') await request.delete(`${api}/widgets/${ulid}`, { headers });
    for (const path of made) await request.delete(api + path, { headers });
  }
});

async function write(page: Page, sql: string) {
  await page.locator('.view-lines').first().click();
  await page.keyboard.press('Control+A'); // the editor takes the browser of the test for one of Windows
  await page.keyboard.insertText(sql);
}
