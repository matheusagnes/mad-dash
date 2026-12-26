/** Formulas on the explore page: = in the summary, a column from a header, and what is wrong. */
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('a metric is written as a formula, and a column comes from the header of another', async ({
  page,
  request,
}, testInfo) => {
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
  const login = await request.post(`${apiUrl}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  const { token } = (await login.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  const [source] = (await (await request.get(`${apiUrl}/api/v1/datasources`, { headers })).json())
    .data;
  await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(`/explore?datasource=${source.ulid}&table=orders`);

  await page.getByRole('button', { name: 'Resumir', exact: true }).click();
  await page.keyboard.press('=');
  const formula = page.getByRole('textbox', { name: 'Fórmula' });
  await formula.pressSequentially('sum(tot');
  await page.keyboard.press('Enter');
  await expect(formula).toHaveValue('sum(total');
  await formula.pressSequentially(')/count_distinct(selle)');
  await expect(formula).toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByText(/“selle” não existe aqui/)).toBeVisible();
  await page.screenshot({ animations: 'disabled', path: testInfo.outputPath('formula-wrong.png') });
  expect((await new AxeBuilder({ page }).include('[role=dialog]').analyze()).violations).toEqual(
    [],
  );
  await formula.fill('sum(total)/count_distinct(seller)');
  await expect(formula).not.toHaveAttribute('aria-invalid', 'true');
  await page.getByRole('button', { name: 'Formatar' }).click();
  await expect(formula).toHaveValue('sum(total) / count_distinct(seller)');
  await page.getByRole('textbox', { name: 'Nome' }).fill('Por vendedor');
  await page.getByRole('button', { name: 'Aplicar' }).click();
  const result = page.getByRole('region', { name: 'Resultado' });
  await expect(result).toContainText('6.400');

  await page.getByRole('button', { name: 'Agrupar', exact: true }).click();
  await page.getByRole('combobox', { name: /Campo|Agrupar/ }).click();
  await page.getByRole('option', { name: 'Order date', exact: true }).click();
  await page.getByRole('button', { name: 'Aplicar' }).click();
  await expect(result.getByRole('columnheader')).toHaveCount(2);
  const rows = await result.getByRole('row').count();
  await page.getByRole('button', { name: 'Opções de Order date' }).click();
  await page.screenshot({ animations: 'disabled', path: testInfo.outputPath('header-menu.png') });
  await page.getByRole('menuitem', { name: 'Mês', exact: true }).click();
  await expect(result.getByRole('columnheader', { name: /^Mês de Order date/ })).toBeVisible();
  await expect(result.getByRole('row')).toHaveCount(rows);
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: 'Coluna', exact: true }).click();
  await page.getByText('Campos e funções').click();
  await page.screenshot({
    animations: 'disabled',
    path: testInfo.outputPath('column-mobile.png'),
  });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.keyboard.press('Escape');
  await expect(formula).toHaveCount(0);
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
  await page.getByRole('button', { name: 'Resumir', exact: true }).click();
  await page.keyboard.press('=');
  await formula.pressSequentially('round(');
  await page.screenshot({ animations: 'disabled', path: testInfo.outputPath('formula-dark.png') });
});
