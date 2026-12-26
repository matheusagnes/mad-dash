/** A metric is set up on its page, compared with another, and found from the rest of the studio. */
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('a metric has a page, a place in the library, and its table is explained', async ({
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
  const field = (name: string, type: string, label = name) => ({
    name,
    label,
    type,
    table: 'o',
    column: name,
  });
  const model = async (dataSourceUlid: string, name: string, metrics: object[]) => {
    const response = await request.post(`${api}/datasets`, {
      headers,
      data: {
        name,
        dataSourceUlid,
        definition: {
          version: 1,
          primary: 'o',
          tables: [{ alias: 'o', name: 'orders' }],
          joins: [],
          fields: [
            field('seller', 'string', 'Vendedor'),
            field('total', 'number', 'Total'),
            field('order_date', 'date', 'Data do pedido'),
          ],
          metrics,
        },
      },
    });
    expect(response.ok(), await response.text()).toBe(true);
    const { ulid } = (await response.json()).data;
    made.push(ulid);
    return ulid as string;
  };
  const wide = () => page.setViewportSize({ width: 1440, height: 1000 });
  /** Light, dark and narrow, without a mistake of accessibility nor a page that scrolls sideways. */
  const look = async (name: string) => {
    const shot = (suffix: string) =>
      page.screenshot({
        animations: 'disabled',
        fullPage: true,
        path: testInfo.outputPath(`${name}${suffix}.png`),
      });
    const theme = (value: string) =>
      page.evaluate(async (to) => {
        document.documentElement.setAttribute('data-theme', to);
        // A color that is inherited starts to change after the one that it comes from.
        do await new Promise(requestAnimationFrame);
        while (document.getAnimations().some(({ playState }) => playState === 'running'));
      }, value);
    // What is behind a dialog is not there to be read.
    const read = (await page.getByRole('dialog').count()) > 0 ? '[role="dialog"]' : 'body';
    const clean = async () =>
      expect(
        (
          await new AxeBuilder({ page })
            .include(read)
            .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
            .analyze()
        ).violations,
      ).toEqual([]);
    await clean();
    await shot('');
    await theme('dark');
    await clean();
    await shot('-dark');
    await theme('light');
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await shot('-mobile');
    await wide();
  };
  await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
  // Colors in the middle of a change of theme are not the ones that people read.
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await wide();

  try {
    page.setDefaultTimeout(10_000);
    const [source] = await get('/datasources');
    const sales = await model(source.ulid, 'Pedidos da loja', [
      {
        name: 'revenue',
        label: 'Receita',
        agg: 'sum',
        field: 'total',
        description: 'O que foi vendido',
      },
    ]);
    await model(source.ulid, 'Pedidos do site', [
      { name: 'orders', label: 'Pedidos', agg: 'count', field: '*' },
    ]);

    await page.goto('/metrics');
    await expect(page.getByRole('link', { name: 'Receita', exact: true })).toBeVisible();
    await look('list');
    await page.getByRole('link', { name: 'Receita', exact: true }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Receita' })).toBeVisible();
    await expect(page.getByText('O que foi vendido')).toBeVisible();

    await page.getByRole('button', { name: 'Configurar' }).click();
    const settings = page.getByRole('dialog', { name: 'Configurar' });
    await settings.getByRole('checkbox', { name: 'Vendedor' }).click();
    await settings.getByRole('switch').click();
    await look('settings');
    await settings.getByRole('button', { name: /Salvar/ }).click();
    await expect(settings).toBeHidden();
    await page.getByRole('button', { name: 'Marcar como verificado' }).click();
    await expect(page.getByText('Verificado', { exact: true })).toBeVisible();

    await page.goto(`/metrics/${sales}/revenue?period=`);
    await page.getByLabel('Ver por').selectOption({ label: 'Vendedor' });
    await expect(page.getByRole('region', { name: 'Receita' }).last()).toContainText('Ana');
    await look('page');

    await page.goto('/metrics');
    await page.getByRole('checkbox', { name: /Receita/ }).click();
    await page.getByRole('checkbox', { name: 'Escolher Pedidos para comparar' }).click();
    await page.getByRole('link', { name: 'Comparar 2 métricas' }).click();
    await expect(page.getByRole('heading', { name: 'Comparar métricas' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Comparar métricas' })).toBeVisible();
    await page.getByRole('checkbox', { name: 'No mesmo gráfico' }).click();
    await expect(page.getByRole('region', { name: 'Pedidos' }).last()).toBeVisible();
    await look('compare');

    const about = await request.put(`${api}/metadata/datasources/${source.ulid}`, {
      headers,
      data: {
        table: 'orders',
        attributes: {
          displayName: 'Pedidos',
          description: 'Um por compra',
          kind: 'transaction',
          library: true,
        },
      },
    });
    expect(about.ok(), await about.text()).toBe(true);
    await page.goto('/library');
    await expect(page.getByRole('link', { name: 'Receita', exact: true })).toBeVisible();
    await expect(page.getByText('Transações')).toBeVisible();
    await look('library');
    await page.getByRole('link', { name: 'Pedidos', exact: true }).click();
    await expect(page.getByText('Um por compra')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Pedidos da loja' }).first()).toBeVisible();
    await look('dictionary');
    await page.getByRole('link', { name: 'Quantas linhas existem?' }).click();
    await expect(page).toHaveURL(/\/explore/);
    await expect(page.getByRole('region', { name: 'Resultado' })).toBeVisible();

    await page.goto('/data');
    await expect(page.getByRole('link', { name: 'Histórico de Pedidos da loja' })).toBeVisible();
    await look('data');

    await page.goto(`/models/${sales}`);
    await page.getByLabel('Achar registros na busca').selectOption({ label: 'Vendedor' });
    await expect(page.getByText('Busca salva.')).toBeVisible();
    await page.screenshot({ path: testInfo.outputPath('model.png') });
    await page.keyboard.press('Control+K');
    await page.getByRole('combobox').last().fill('ana');
    const record = page.getByRole('option', { name: /^Ana/ });
    await expect(record).toBeVisible();
    await look('search');
    await record.first().click();
    await expect(page.getByText('Vendedor = Ana')).toBeVisible();
  } finally {
    const [source] = await get('/datasources');
    await request.delete(`${api}/metadata/datasources/${source.ulid}?table=orders`, { headers });
    for (const ulid of made) await request.delete(`${api}/datasets/${ulid}`, { headers });
  }
});
