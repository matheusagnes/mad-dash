import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('a new small business opens real sample results in one click and reopens its edited dashboard', async ({
  page,
}, testInfo) => {
  test.setTimeout(60_000);
  page.setDefaultTimeout(10_000);
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto('/register');
  await page.getByLabel('Nome', { exact: true }).fill('Business sample review');
  await page.getByLabel('Nome da organização').fill(`Sample review ${Date.now()}`);
  await page.getByLabel('E-mail').fill(`business-sample-${Date.now()}@example.test`);
  await page.getByLabel('Senha', { exact: true }).fill('Product-review-2026!');
  await page.getByLabel('Confirmar senha').fill('Product-review-2026!');
  await page.getByRole('button', { name: 'Criar conta', exact: true }).click();
  await expect(page).toHaveURL(/getting-started/);
  await expect(page.getByText(/Dados fictícios de junho a agosto de 2026/)).toBeVisible();
  const response = page.waitForResponse(
    (response) =>
      response.url().endsWith('/onboarding/sample-data') && response.request().method() === 'POST',
  );
  await page.getByRole('button', { name: 'Carregar dados de exemplo', exact: true }).click();
  const installed = await response;
  expect(installed.ok()).toBe(true);
  const sample = (await installed.json()).data;
  expect(installed.request().postDataJSON()).toEqual({ locale: 'pt-BR' });
  await expect(page).toHaveURL(new RegExp(`/dashboards/${sample.dashboard.ulid}$`));
  await expect(
    page.getByRole('heading', { name: 'Minha empresa · exemplo', exact: true }),
  ).toBeVisible();
  await expect(page.getByText('Ticket médio', { exact: true })).toBeVisible();
  await expect(page.getByText(/5\.060,00/).first()).toBeVisible();
  await expect(page.getByText(/1\.350,00/).first()).toBeVisible();
  await expect(page.locator('.block-goal-context')).toContainText('2026-08-31');
  await page.screenshot({
    path: testInfo.outputPath('business-sample-desktop.png'),
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'sm');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  // The note goes to the top of a phone, and has no contrast until it has appeared.
  await page.waitForFunction(() =>
    document.getAnimations().every(({ playState }) => playState !== 'running'),
  );
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({
    path: testInfo.outputPath('business-sample-mobile.png'),
    fullPage: true,
  });

  const closeToast = page.getByRole('button', { name: 'Close toast' });
  if (await closeToast.isVisible()) await closeToast.click();
  await page.locator('[data-sonner-toast]').waitFor({ state: 'hidden' });
  await page.locator('.block-goal-context').scrollIntoViewIfNeeded();
  await expect(page.locator('.block-goal-context')).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('business-sample-goal-mobile.png') });
  await page
    .getByText('Saldo em atraso por cliente · 01/09/2026', { exact: true })
    .scrollIntoViewIfNeeded();
  await expect(
    page.getByText('Saldo em atraso por cliente · 01/09/2026', { exact: true }),
  ).toBeVisible();
  await page
    .locator('[data-widget]')
    .last()
    .screenshot({ path: testInfo.outputPath('business-sample-receivables-mobile.png') });

  // Normal authoring API: reopening the sample must keep this edit and its URL.
  const token = await page.evaluate(() => sessionStorage.getItem('md.session.token'));
  const headers = { Authorization: `Bearer ${token}` };
  const edited = await page.request.patch(`/api/v1/dashboards/${sample.dashboard.ulid}`, {
    headers,
    data: { name: 'Minha loja · versão editada' },
  });
  expect(edited.ok()).toBe(true);
  await page.goto('/getting-started');
  await page.getByTestId('setup-step-1').getByRole('button', { name: 'Fazer de novo' }).click();
  const reopenedResponse = page.waitForResponse(
    (response) =>
      response.url().endsWith('/onboarding/sample-data') && response.request().method() === 'POST',
  );
  await page.getByRole('button', { name: 'Abrir o painel de exemplo', exact: true }).click();
  expect((await (await reopenedResponse).json()).data.created).toBe(false);
  await expect(page).toHaveURL(new RegExp(`/dashboards/${sample.dashboard.ulid}$`));
  await expect(
    page.getByRole('heading', { name: 'Minha loja · versão editada', exact: true }),
  ).toBeVisible();
  expect(errors).toEqual([]);
});
