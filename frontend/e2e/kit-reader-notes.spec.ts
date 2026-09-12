import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('kit definitions are reviewed, saved and readable with the calculated result', async ({
  page,
  request,
}, testInfo) => {
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
  const login = await request.post(`${apiUrl}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  expect(login.ok()).toBe(true);
  const { token } = (await login.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  const sources = (await (await request.get(`${apiUrl}/api/v1/datasources`, { headers })).json())
    .data;
  expect(sources).toHaveLength(1);
  let dashboard: string | undefined;
  const widgets: string[] = [];
  const datasets = new Set<string>();
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  const source = 'Vendas do ERP fictício · pedidos pagos';
  try {
    await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto(`/kits?datasource=${sources[0].ulid}&table=orders`);
    await page.getByLabel('Data da venda', { exact: true }).selectOption('order_date');
    await page.getByLabel('Valor da venda', { exact: true }).selectOption('total');
    await page.locator('#kit-group').selectOption('seller');
    await page.getByLabel('Filtrar por situação (opcional)').selectOption('status');
    await page.getByLabel('Situação que será incluída').fill('paid');
    await page.locator('#kit-currency').selectOption('BRL');
    await page.getByLabel('Origem para os leitores (opcional)').fill(source);
    const previewResponse = page.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === '/api/v1/browse/business-kits/preview' &&
        response.request().method() === 'POST',
    );
    await page.getByRole('button', { name: 'Validar mapeamento' }).click();
    const preview = await previewResponse;
    expect(preview.ok()).toBe(true);
    const cards = (await preview.json()).data.cards;
    expect(cards).toHaveLength(4);
    const review = page.getByRole('status').filter({ hasText: cards[0].name });
    await expect(review).toContainText(cards[0].readerNotes.definition);
    await expect(review).toContainText('Incluir somente Status = "paid"');
    await expect(review).toContainText('até 50 dias com registros');
    expect((await new AxeBuilder({ page }).include('main').analyze()).violations).toEqual([]);
    await review.getByText(cards[0].name, { exact: true }).scrollIntoViewIfNeeded();
    await page.screenshot({ path: testInfo.outputPath('kit-notes-review-desktop.png') });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    expect((await new AxeBuilder({ page }).include('main').analyze()).violations).toEqual([]);
    await review.getByText(cards[0].name, { exact: true }).scrollIntoViewIfNeeded();
    await page.screenshot({ path: testInfo.outputPath('kit-notes-review-mobile.png') });
    const createResponse = page.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === '/api/v1/browse/business-kits' &&
        response.request().method() === 'POST',
    );
    await page.getByRole('button', { name: 'Criar dashboard editável' }).click();
    const created = await createResponse;
    expect(created.status()).toBe(201);
    const result = (await created.json()).data;
    dashboard = result.ulid;
    widgets.push(
      ...result.layout.items
        .filter((item: { widget?: string }) => item.widget)
        .map((item: { widget: string }) => item.widget),
    );
    expect(result.publishedVersion).toBeNull();
    expect(widgets).toHaveLength(4);
    for (const ulid of widgets) {
      const detail = (
        await (await request.get(`${apiUrl}/api/v1/widgets/${ulid}`, { headers })).json()
      ).data;
      datasets.add(detail.dataset.ulid);
      const expected = cards.find(
        (card: { name: string }) => card.name === detail.name,
      ).readerNotes;
      expect(detail.spec.display.style.readerNotes).toEqual(expected);
      const rendered = await (
        await request.get(`${apiUrl}/api/v1/widgets/${ulid}/render`, { headers })
      ).json();
      expect(rendered.meta.readerNotes).toEqual(expected);
      if (detail.spec.display.type === 'kpis') {
        expect(Number(rendered.data.block.items[1].value)).toBe(14130);
        await page.goto(`/widgets/${ulid}`);
        await page.getByText('Sobre esta análise', { exact: true }).click();
        await expect(page.locator('.reader-info')).toContainText(expected.definition);
        await expect(page.locator('.reader-info')).toContainText(source);
        await expect(page.locator('.reader-info')).toContainText('Moeda (BRL)');
        await page.screenshot({
          path: testInfo.outputPath('kit-notes-reader-mobile.png'),
          fullPage: true,
        });
      }
    }
    expect(errors).toEqual([]);
  } finally {
    if (dashboard)
      expect(
        (await request.delete(`${apiUrl}/api/v1/dashboards/${dashboard}`, { headers })).ok(),
      ).toBe(true);
    for (const widget of widgets)
      expect((await request.delete(`${apiUrl}/api/v1/widgets/${widget}`, { headers })).ok()).toBe(
        true,
      );
    for (const dataset of datasets)
      expect((await request.delete(`${apiUrl}/api/v1/datasets/${dataset}`, { headers })).ok()).toBe(
        true,
      );
  }
});
