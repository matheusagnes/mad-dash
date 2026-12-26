/** Another source in the question, and the answer to a saved question as the source of another. */
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';

test.use({ locale: 'pt-BR' });

const revenue = {
  display: { type: 'table' },
  query: { dimensions: ['seller'], metrics: ['revenue'] },
};

test('a saved question is joined to the orders without counting twice, and is asked about', async ({
  page,
  request,
}, testInfo) => {
  const api = `${process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773'}/api/v1`;
  const login = await request.post(`${api}/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  const owner = (await login.json()).data;
  const headers = { Authorization: `Bearer ${owner.token}` };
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
  await page.addInitScript(
    (token) => sessionStorage.setItem('md.session.token', token),
    owner.token,
  );
  await page.setViewportSize({ width: 1440, height: 1000 });

  try {
    const [source] = await get('/datasources');
    const model = await post('/datasets', {
      name: 'Pedidos da loja',
      dataSourceUlid: source.ulid,
      definition: {
        version: 1,
        primary: 'o',
        tables: [{ alias: 'o', name: 'orders' }],
        joins: [],
        fields: ['seller', 'channel', 'total'].map((column) => ({
          name: column,
          label: { seller: 'Vendedor', channel: 'Canal', total: 'Total' }[column],
          type: column === 'total' ? 'number' : 'string',
          table: 'o',
          column,
        })),
        metrics: [{ name: 'revenue', label: 'Receita', agg: 'sum', field: 'total' }],
      },
    });
    const saved = await post('/widgets', {
      name: 'Receita de cada vendedor',
      kind: 'model',
      datasetUlid: model,
      spec: revenue,
    });
    const board = await post('/dashboards', { name: 'Metas da equipe' });

    await page.goto(`/explore?model=${model}`);
    // Only the keyboard, to choose what to join.
    await page.getByRole('button', { name: 'Juntar', exact: true }).press('Enter');
    const form = page.getByRole('dialog', { name: 'Juntar' });
    await expect(form.getByRole('option', { name: 'Receita de cada vendedor' })).toBeVisible();
    await page.keyboard.type('receita de cada');
    await page.keyboard.press('Enter');
    await choose(page, 'Campo da pergunta, condição 1', 'Vendedor');
    await choose(page, 'Campo de Receita de cada vendedor, condição 1', 'Vendedor');
    await page.screenshot({ animations: 'disabled', path: testInfo.outputPath('join-form.png') });
    expect((await new AxeBuilder({ page }).include('[role=dialog]').analyze()).violations).toEqual(
      [],
    );
    await form.getByRole('button', { name: 'Aplicar' }).click();
    await expect(form).toHaveCount(0);

    // The total of a seller is next to each of their orders, and still counts once.
    await page.getByRole('button', { name: 'Resumir', exact: true }).click();
    await choose(page, 'Métrica', 'Receita');
    await page.getByRole('button', { name: 'Aplicar' }).click();
    await page.getByRole('button', { name: 'Resumir', exact: true }).click();
    await choose(page, 'Resumir', 'Receita (Receita de cada vendedor)');
    await page.getByRole('button', { name: 'Aplicar' }).click();
    const result = page.getByRole('region', { name: 'Resultado' });
    await expect(result.getByText(/19\.200/)).toHaveCount(2);
    await expect(page.getByText(/A junção repete linhas\. Nos números/)).toBeVisible();

    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
    await page.screenshot({
      animations: 'disabled',
      path: testInfo.outputPath('joins-desktop.png'),
      fullPage: true,
    });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({
      animations: 'disabled',
      path: testInfo.outputPath('joins-mobile.png'),
      fullPage: true,
    });
    await page.getByRole('button', { name: 'Juntar', exact: true }).click();
    await page.screenshot({
      animations: 'disabled',
      path: testInfo.outputPath('join-list-mobile.png'),
    });
    await page.keyboard.press('Escape');
    await page.setViewportSize({ width: 1440, height: 1000 });

    await page.reload();
    await expect(result.getByText(/19\.200/)).toHaveCount(2);
    await page.getByRole('button', { name: 'Salvar análise', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Salvar análise' });
    await dialog.getByRole('textbox', { name: 'Nome' }).fill('Receita conferida');
    await dialog.getByRole('combobox', { name: 'Adicionar a um dashboard' }).click();
    await page.getByRole('option', { name: 'Metas da equipe' }).click();
    await dialog.getByRole('switch', { name: /Só neste dashboard/ }).click();
    await page.screenshot({
      animations: 'disabled',
      path: testInfo.outputPath('save-only-there.png'),
    });
    await dialog.getByRole('button', { name: 'Salvar', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    const [card] = await get(`/widgets?dashboard=${board}`);
    made.unshift(`/widgets/${card.ulid}`);
    const library = async () =>
      ((await get('/widgets?perPage=100')) as Array<{ name: string }>).map(({ name }) => name);
    expect(await library()).not.toContain('Receita conferida');

    await page.goto(`/widgets/${card.ulid}/edit`);
    await page.getByRole('button', { name: 'Colocar na biblioteca' }).click();
    await expect(page.getByText('Agora está na biblioteca.')).toBeVisible();
    expect(await library()).toContain('Receita conferida');

    await page.goto(`/widgets/${saved}`);
    await page.getByRole('link', { name: 'Perguntar sobre este resultado' }).click();
    await expect(result).toContainText('Ana');
    await page.getByRole('button', { name: 'Resumir', exact: true }).click();
    await choose(page, 'Resumir', 'Receita');
    await choose(page, 'Como', 'Média');
    await page.getByRole('button', { name: 'Aplicar' }).click();
    await expect(result).toContainText('6.400');
    await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
    await page.screenshot({
      animations: 'disabled',
      path: testInfo.outputPath('question-source-dark.png'),
      fullPage: true,
    });
  } finally {
    for (const path of made) await request.delete(api + path, { headers });
  }
});

async function choose(page: Page, label: string, option: string) {
  await page.getByRole('combobox', { name: label, exact: true }).click();
  await page.getByRole('option', { name: option, exact: true }).click();
}
