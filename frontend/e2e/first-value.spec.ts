import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('a new workspace goes from CSV to a real dashboard without SQL or manual schema sync', async ({
  page,
}, testInfo) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await page.goto('/register');
  await page.getByLabel('Nome', { exact: true }).fill('Product review');
  await page.getByLabel('Nome da organização').fill(`Small business ${Date.now()}`);
  await page.getByLabel('E-mail').fill(`review-${Date.now()}@example.test`);
  await page.getByLabel('Senha', { exact: true }).fill('Product-review-2026!');
  await page.getByLabel('Confirmar senha').fill('Product-review-2026!');
  await page.getByRole('button', { name: 'Criar conta', exact: true }).click();
  await expect(page).toHaveURL(/getting-started/);
  await page.screenshot({ path: testInfo.outputPath('onboarding.png'), fullPage: true });
  await page.getByRole('button', { name: 'Enviar uma planilha: Excel, ODS ou CSV' }).click();
  await page.getByLabel('Arquivo da planilha').setInputFiles({
    name: 'vendas.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from(
      'sold_on,total,region\n2026-01-01,100,North\n2026-02-01,200,South\n2026-03-01,300,North\n',
    ),
  });
  await page.getByRole('button', { name: 'Enviar', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Seus dados estão prontos' })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('csv-ready.png') });
  await page.getByRole('button', { name: 'Criar dashboard com estes dados' }).click();
  await expect(page).toHaveURL(/\/dashboards\/[^/]+$/);
  await expect(page.locator('h1')).toContainText('vendas');
  await expect(page.getByText('Registros', { exact: true }).first()).toBeVisible();
  await expect(page.getByText('600', { exact: true }).first()).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('first-dashboard.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'sm');
  await expect
    .poll(() =>
      page
        .locator('[data-layout-key]')
        .evaluateAll((cells) =>
          cells.every((cell) => cell.getBoundingClientRect().right <= window.innerWidth),
        ),
    )
    .toBe(true);
  await page.screenshot({
    path: testInfo.outputPath('first-dashboard-mobile.png'),
    fullPage: true,
  });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );
  expect(errors).toEqual([]);

  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto('/home');
  await expect(page.getByRole('heading', { name: 'Seu negócio em um só lugar' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Conexões', exact: true })).not.toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('home.png'), fullPage: true });
  await page.getByRole('link', { name: 'Configurações', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/team$/);
  await page.getByRole('link', { name: 'Cache', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/cache$/);
  await expect(
    page.getByRole('heading', { name: 'Cache de resultados', exact: true }),
  ).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Membros', exact: true })).not.toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('settings.png'), fullPage: true });

  await page.goto('/home');
  await page.getByRole('link', { name: /^Kits de negócio/ }).click();
  await page.getByLabel('Tabela e conexão').selectOption({ label: 'vendas · Uploads' });
  await page.getByLabel('Data da venda').selectOption('sold_on');
  await page.getByLabel('Valor da venda').selectOption('total');
  await page.getByLabel('Canal, vendedor ou categoria').selectOption('region');
  await page.getByLabel('Moeda dos valores').selectOption('BRL');
  await page.getByLabel('Nome do dashboard').fill('Vendas da empresa');
  await page.getByRole('button', { name: 'Validar mapeamento' }).click();
  await expect(page.getByRole('button', { name: 'Criar dashboard editável' })).toBeEnabled();
  await page.screenshot({ path: testInfo.outputPath('business-kit.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );
  await page.screenshot({ path: testInfo.outputPath('business-kit-mobile.png'), fullPage: true });
  await page.getByRole('button', { name: 'Criar dashboard editável' }).click();
  await expect(page).toHaveURL(/\/dashboards\/[^/]+\/edit$/);
  await page.goto(page.url().replace(/\/edit$/, ''));
  await expect(page.getByText('Valor vendido', { exact: true }).first()).toBeVisible();
  await expect(page.getByText(/600,00/).first()).toBeVisible();
  await page.screenshot({
    path: testInfo.outputPath('business-kit-dashboard.png'),
    fullPage: true,
  });
  expect(errors).toEqual([]);
});
