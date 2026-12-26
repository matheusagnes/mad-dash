/** Asking about the answer to a question: the average of what each seller sold. */
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('a summary is summarized again, with a column of the question, and saved over itself', async ({
  page,
  request,
}, testInfo) => {
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
  const login = await request.post(`${apiUrl}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  const owner = (await login.json()).data;
  const headers = { Authorization: `Bearer ${owner.token}` };
  const [source] = (await (await request.get(`${apiUrl}/api/v1/datasources`, { headers })).json())
    .data;
  await page.addInitScript(
    (token) => sessionStorage.setItem('md.session.token', token),
    owner.token,
  );
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(`/explore?datasource=${source.ulid}&table=orders`);

  await pick(page, 'Agrupar', /Campo|Agrupar/, 'Seller');
  await pick(page, 'Resumir', 'Métrica', 'Soma de Total');
  const result = page.getByRole('region', { name: 'Resultado' });
  await expect(result).toContainText('Ana');

  await page.getByRole('button', { name: 'Nova etapa' }).click();
  // 6,450, 6,390 and 6,360: the average of the three, and not of the orders.
  await page.getByRole('button', { name: 'Resumir', exact: true }).click();
  await choose(page, 'Resumir', 'Soma de Total');
  await choose(page, 'Como', 'Média');
  await page.getByRole('button', { name: 'Aplicar' }).click();
  await expect(result).toContainText('6.400');

  await page.getByRole('button', { name: 'Prévia da etapa 1' }).click();
  const first = page.getByRole('dialog', { name: 'Prévia da etapa 1' });
  await expect(first).toContainText('Bruno');
  await expect(first.getByRole('row')).toHaveCount(4);
  await page.keyboard.press('Escape');

  // A tenth more, before anything is added up.
  await page.getByRole('button', { name: 'Etapa 1', exact: true }).click();
  await page.getByRole('button', { name: 'Coluna', exact: true }).click();
  await page.getByLabel('Nome da coluna').fill('Com taxa');
  await page.getByRole('textbox', { name: 'Fórmula' }).fill('total * 1.1');
  await page.getByRole('button', { name: 'Aplicar' }).click();
  await page.getByRole('button', { name: 'Resumir', exact: true }).click();
  await choose(page, 'Métrica', 'Outro cálculo…');
  await choose(page, 'Resumir', 'Com taxa');
  await page.getByRole('button', { name: 'Aplicar' }).click();
  await page.getByRole('button', { name: 'Prévia da etapa 1' }).click();
  await expect(first).toContainText('7.095');
  await page.keyboard.press('Escape');
  await expect(first).toHaveCount(0);

  // The answer is pale while the next one comes, and that is not how anybody reads it.
  await expect(async () => {
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  }).toPass({ timeout: 15_000 });
  await page.screenshot({ path: testInfo.outputPath('steps-desktop.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({ path: testInfo.outputPath('steps-mobile.png'), fullPage: true });
  await page.setViewportSize({ width: 1440, height: 1000 });

  await page.reload();
  await expect(result).toContainText('6.400');

  await page.getByRole('button', { name: 'Salvar análise', exact: true }).click();
  await page.getByRole('dialog').getByRole('textbox', { name: 'Nome' }).fill('Média por vendedor');
  await page.getByRole('dialog').getByRole('button', { name: 'Salvar', exact: true }).click();
  await expect(page).toHaveURL(/\/widgets\/[^/]+\/edit$/);
  const ulid = new URL(page.url()).pathname.split('/')[2];
  const saved = async () =>
    (await (await request.get(`${apiUrl}/api/v1/widgets/${ulid}`, { headers })).json()).data;
  try {
    expect((await saved()).spec.query.steps).toHaveLength(1);
    await expect(page.getByText('Pergunta com etapas ou cálculos próprios')).toBeVisible();

    await page.goto(`/explore?widget=${ulid}`);
    await page.getByRole('button', { name: 'Remover a etapa 2' }).click();
    await page.getByRole('button', { name: 'Salvar análise', exact: true }).click();
    await expect(
      page.getByRole('switch', { name: /Atualizar “Média por vendedor”/ }),
    ).toBeChecked();
    await page.getByRole('dialog').getByRole('button', { name: 'Salvar', exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/widgets/${ulid}/edit$`));
    expect((await saved()).spec.query.steps).toBeUndefined();
  } finally {
    const { dataset } = await saved();
    await request.delete(`${apiUrl}/api/v1/widgets/${ulid}`, { headers });
    await request.delete(`${apiUrl}/api/v1/datasets/${dataset.ulid}`, { headers });
  }
});

async function choose(page: Page, label: string | RegExp, option: string) {
  await page.getByRole('combobox', { name: label }).click();
  await page.getByRole('option', { name: option, exact: true }).click();
}

async function pick(page: Page, button: string, label: string | RegExp, option: string) {
  await page.getByRole('button', { name: button, exact: true }).click();
  await choose(page, label, option);
  await page.getByRole('button', { name: 'Aplicar' }).click();
}
