import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('reviewed table question returns correct monthly values, supports undo and saves unchanged', async ({
  page,
  request,
}, testInfo) => {
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
  const login = await request.post(`${apiUrl}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  expect(login.ok()).toBe(true);
  const owner = (await login.json()).data;
  const headers = { Authorization: `Bearer ${owner.token}` };
  const sources = (await (await request.get(`${apiUrl}/api/v1/datasources`, { headers })).json())
    .data;
  expect(sources).toHaveLength(1);
  const source = sources[0];
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  const previewRequests: unknown[] = [];
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === '/api/v1/widgets/preview')
      previewRequests.push(request.postDataJSON());
  });
  await page.addInitScript(
    (token) => sessionStorage.setItem('md.session.token', token),
    owner.token,
  );
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(`/explore?datasource=${source.ulid}&table=orders`);
  await expect(page.getByRole('heading', { name: 'O que você quer descobrir?' })).toBeVisible();
  await page.getByRole('button', { name: 'Acompanhar ao longo do tempo' }).click();
  const dialog = page.getByRole('dialog', { name: 'O que você quer descobrir?' });
  await expect(dialog.getByRole('button', { name: 'Gerar análise' })).toBeDisabled();
  await dialog.getByRole('combobox', { name: 'O que medir' }).selectOption('sum_total');
  await expect(dialog.getByRole('button', { name: 'Gerar análise' })).toBeDisabled();
  await dialog.getByRole('combobox', { name: 'Qual data usar' }).selectOption('order_date');
  await expect(dialog.getByRole('status')).toContainText('Soma de Total por Order date');
  await dialog.evaluate(async (element) => {
    await Promise.all(
      element
        .getAnimations({ subtree: true })
        .map((animation) => animation.finished.catch(() => {})),
    );
  });
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({ path: testInfo.outputPath('guided-review-desktop.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({ path: testInfo.outputPath('guided-review-mobile.png'), fullPage: true });
  expect(previewRequests).toHaveLength(0);
  const previewResponse = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/v1/widgets/preview' &&
      response.request().method() === 'POST',
  );
  await dialog.getByRole('button', { name: 'Gerar análise' }).click();
  const preview = await previewResponse;
  expect(preview.ok()).toBe(true);
  const previewBody = await preview.json();
  expect(preview.request().postDataJSON().spec.query).toMatchObject({
    dimensions: [{ field: 'order_date', bucket: 'month' }],
    metrics: ['sum_total'],
    filters: [],
    orderBy: [{ ref: 'order_date', dir: 'asc' }],
  });
  // The fixture includes paid, cancelled and pending orders; the guide adds no status filter.
  expect(previewBody.data.block.xLabels).toEqual(['2026-06-01', '2026-07-01', '2026-08-01']);
  expect(previewBody.data.block.series[0].points).toEqual([5980, 6400, 6820]);
  await expect(page.getByLabel('Pergunta atual', { exact: true })).toContainText('Soma de Total');
  await page.getByRole('button', { name: 'Desfazer', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'O que você quer descobrir?' })).toBeVisible();
  await page.getByRole('button', { name: 'Refazer', exact: true }).click();
  await expect(page.getByLabel('Pergunta atual', { exact: true })).toContainText('Order date');
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.getByRole('button', { name: 'Perguntas guiadas', exact: true }).click();
  await dialog.getByRole('combobox', { name: 'Pergunta', exact: true }).selectOption('ranking');
  await dialog.getByRole('combobox', { name: 'O que medir' }).selectOption('sum_total');
  await dialog.getByRole('combobox', { name: 'Comparar por' }).selectOption('seller');
  const ranked = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/v1/widgets/preview' &&
      response.request().method() === 'POST',
  );
  await dialog.getByRole('button', { name: 'Gerar análise' }).click();
  const ranking = await ranked;
  expect(ranking.ok()).toBe(true);
  const rankingBody = await ranking.json();
  expect(ranking.request().postDataJSON().spec.query.limit).toBe(10);
  expect(rankingBody.data.block.data).toMatchObject([
    { label: 'Ana', value: 6450 },
    { label: 'Bruno', value: 6390 },
    { label: 'Carla', value: 6360 },
  ]);
  await page.getByRole('button', { name: 'Desfazer', exact: true }).click();
  await expect(page.getByLabel('Pergunta atual', { exact: true })).toContainText('Order date');
  await page.getByRole('button', { name: 'Perguntas guiadas', exact: true }).click();
  await dialog.getByRole('combobox', { name: 'O que medir' }).selectOption('rows');
  const counted = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/v1/widgets/preview' &&
      response.request().method() === 'POST',
  );
  await dialog.getByRole('button', { name: 'Gerar análise' }).click();
  const count = await counted;
  expect(count.ok()).toBe(true);
  expect((await count.json()).data.block.items[0].value).toBe('36');
  await page.getByRole('button', { name: 'Desfazer', exact: true }).click();
  await expect(page.getByLabel('Pergunta atual', { exact: true })).toContainText('Order date');
  const createdModels: string[] = [];
  let widgetUlid: string | null = null;
  page.on('response', async (response) => {
    if (
      new URL(response.url()).pathname === '/api/v1/datasets' &&
      response.request().method() === 'POST' &&
      response.status() === 201
    )
      createdModels.push((await response.json()).data.ulid);
  });
  try {
    await page.getByRole('button', { name: 'Salvar análise', exact: true }).click();
    const saveDialog = page.getByRole('dialog');
    await saveDialog.getByRole('textbox', { name: 'Nome' }).fill('Pergunta guiada verificada');
    const saved = page.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === '/api/v1/widgets' &&
        response.request().method() === 'POST' &&
        response.status() === 201,
    );
    await saveDialog.getByRole('button', { name: 'Salvar', exact: true }).click();
    const widget = (await (await saved).json()).data;
    widgetUlid = widget.ulid;
    await expect(page).toHaveURL(new RegExp(`/widgets/${widget.ulid}/edit$`));
    const detail = (
      await (await request.get(`${apiUrl}/api/v1/widgets/${widget.ulid}`, { headers })).json()
    ).data;
    expect(detail.spec.query).toEqual(preview.request().postDataJSON().spec.query);
    await page.goto(`/widgets/${widget.ulid}`);
    await expect(page.getByRole('heading', { name: 'Pergunta guiada verificada' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Visualização', exact: true })).toBeVisible();
    await page.screenshot({
      path: testInfo.outputPath('guided-saved-analysis.png'),
      fullPage: true,
    });
    expect(errors).toEqual([]);
  } finally {
    if (widgetUlid) await request.delete(`${apiUrl}/api/v1/widgets/${widgetUlid}`, { headers });
    for (const ulid of createdModels)
      await request.delete(`${apiUrl}/api/v1/datasets/${ulid}`, { headers });
  }
});
