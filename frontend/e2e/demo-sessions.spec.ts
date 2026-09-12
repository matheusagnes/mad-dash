import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('anonymous visitors edit separate examples, restart safely and return to the demo after revocation', async ({
  page,
  browser,
}, testInfo) => {
  test.setTimeout(90_000);
  page.setDefaultTimeout(10_000);
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  const failed: string[] = [];
  page.on('response', (response) => {
    if (
      response.status() >= 400 &&
      response.url().includes('/api/v1/') &&
      !response.url().endsWith('/auth/me')
    )
      failed.push(`${response.status()} ${new URL(response.url()).pathname}`);
  });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(process.env.PLAYWRIGHT_DEMO_EXTERNAL_SERVER === '1' ? '/' : '/demo');
  await expect(page).toHaveURL(/\/demo$/);
  await page.getByRole('button', { name: 'English', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Understand your business through data' })).toBeVisible();
  await page.getByRole('button', { name: 'Português', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Entenda seu negócio com dados' })).toBeVisible();
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({ path: testInfo.outputPath('demo-entry.png'), fullPage: true });
  const firstCreated = page.waitForResponse((response) =>
    response.url().endsWith('/demo/sessions'),
  );
  await page.getByRole('button', { name: 'Experimentar com dados de exemplo' }).click();
  const firstResponse = await firstCreated;
  expect(firstResponse.ok(), await firstResponse.text()).toBe(true);
  const first = (await firstResponse.json()).data;
  await expect(page).toHaveURL(new RegExp(`/dashboards/${first.demo.dashboardUlid}$`));
  await expect(page.getByRole('complementary', { name: 'Seu espaço de teste' })).toBeVisible();
  await expect(page.getByText(/5\.060,00/).first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'Compartilhar', exact: true })).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole('button', { name: 'Recomeçar', exact: true })).toBeVisible();

  const mobile = await browser.newContext({
    locale: 'pt-BR',
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
  });
  const visitor = await mobile.newPage();
  visitor.setDefaultTimeout(10_000);
  try {
    await visitor.goto(new URL('/demo', page.url()).href);
    const secondCreated = visitor.waitForResponse((response) =>
      response.url().endsWith('/demo/sessions'),
    );
    await visitor.getByRole('button', { name: 'Experimentar com dados de exemplo' }).click();
    const second = (await (await secondCreated).json()).data;
    expect(second.demo.dashboardUlid).not.toBe(first.demo.dashboardUlid);
    await expect(visitor.getByText(/5\.060,00/).first()).toBeVisible();
    const foreign = await visitor.request.get(
      new URL(`/api/v1/dashboards/${first.demo.dashboardUlid}`, page.url()).href,
      { headers: { Authorization: `Bearer ${second.token}` } },
    );
    expect(foreign.status()).toBe(404);
    expect(await visitor.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    expect((await new AxeBuilder({ page: visitor }).analyze()).violations).toEqual([]);
    await visitor.screenshot({ path: testInfo.outputPath('demo-mobile.png'), fullPage: true });

    const goal = await page.locator('[data-widget]').nth(2).getAttribute('data-widget');
    await page.goto(`/widgets/${goal}/edit`);
    await expect(page.getByLabel('Valor da meta')).toHaveValue('6000');
    await page.getByLabel('Valor da meta').fill('8000');
    await page.getByRole('button', { name: 'Aplicar meta', exact: true }).click();
    await page.getByRole('button', { name: 'Salvar', exact: true }).click();
    await expect(page.getByText('Alterações salvas', { exact: true })).toBeVisible();
    await page.reload();
    await expect(page.getByLabel('Valor da meta')).toHaveValue('8000');

    await page.getByRole('button', { name: 'Recomeçar', exact: true }).click();
    await page.getByRole('button', { name: 'Continuar nesta sessão', exact: true }).click();
    await expect(page.getByLabel('Valor da meta')).toHaveValue('8000');
    await page.getByRole('button', { name: 'Recomeçar', exact: true }).click();
    const replacementCreated = page.waitForResponse((response) =>
      response.url().endsWith('/demo/reset'),
    );
    await page.getByRole('button', { name: 'Descartar alterações e recomeçar' }).click();
    const replacementResponse = await replacementCreated;
    expect(replacementResponse.ok(), await replacementResponse.text()).toBe(true);
    const replacement = (await replacementResponse.json()).data;
    expect(replacement.demo.dashboardUlid).not.toBe(first.demo.dashboardUlid);
    await expect(page).toHaveURL(new RegExp(`/dashboards/${replacement.demo.dashboardUlid}$`));
    await expect(page.locator('.block-goal-context')).toContainText('84,3%');
    const old = await page.request.get('/api/v1/auth/me', {
      headers: { Authorization: `Bearer ${first.token}` },
    });
    expect(old.status()).toBe(401);
    await visitor.reload();
    await expect(visitor).toHaveURL(new RegExp(`/dashboards/${second.demo.dashboardUlid}$`));
    await expect(visitor.locator('.block-goal-context')).toContainText('84,3%');
    await page.goto('/connections/new');
    await expect(
      page.getByRole('heading', { name: 'Continue na sua própria instalação' }),
    ).toBeVisible();
    expect(failed).toEqual([]);
    expect(errors).toEqual([]);

    // The ordinary 401 boot path handles expired/revoked demo credentials.
    await page.evaluate((token) => sessionStorage.setItem('md.session.token', token), first.token);
    await page.reload();
    await expect(page).toHaveURL(/\/demo$/);
    await expect(
      page.getByRole('button', { name: 'Experimentar com dados de exemplo' }),
    ).toBeVisible();
  } finally {
    await mobile.close();
  }
});
