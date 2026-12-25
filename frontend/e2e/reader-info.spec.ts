import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('author notes save through the editor and published readers retain their definition', async ({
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
  let widget: string | undefined;
  let dashboard: string | undefined;
  const definition = 'Soma dos valores de todos os pedidos, incluindo pendentes e cancelados.';
  const source = 'Planilha fictícia de vendas · junho a agosto de 2026';
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  try {
    const created = await request.post(`${apiUrl}/api/v1/widgets`, {
      headers,
      data: {
        name: 'Vendas explicadas',
        kind: 'sql',
        dataSourceUlid: sources[0].ulid,
        spec: {
          sql: 'SELECT SUM(total) AS total FROM orders',
          params: [],
          display: { type: 'kpis', style: { format: { kind: 'currency', currency: 'BRL' } } },
        },
      },
    });
    expect(created.status()).toBe(201);
    widget = (await created.json()).data.ulid;
    await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto(`/widgets/${widget}/edit`);
    await page.getByRole('tab', { name: 'Visual', exact: true }).click();
    await page.getByText('Explique esta análise', { exact: true }).click();
    await page.getByLabel('Definição', { exact: true }).fill(definition);
    await page.getByLabel('Origem descrita pelo autor', { exact: true }).fill(source);
    await page.getByRole('button', { name: 'Salvar', exact: true }).click();
    await expect
      .poll(
        async () =>
          (await (await request.get(`${apiUrl}/api/v1/widgets/${widget}`, { headers })).json()).data
            .spec.display.style.readerNotes,
      )
      .toEqual({ definition, source });
    await page.goto(`/widgets/${widget}`);
    await page.getByText('Sobre esta análise', { exact: true }).click();
    await expect(page.getByText(definition, { exact: true })).toBeVisible();
    await expect(page.locator('.reader-info')).toContainText('Moeda (BRL)');
    expect((await new AxeBuilder({ page }).include('.reader-info').analyze()).violations).toEqual(
      [],
    );
    await page.screenshot({ path: testInfo.outputPath('reader-info-desktop.png'), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.locator('.reader-info').evaluate((el) => el.scrollWidth <= el.clientWidth),
    ).toBe(true);
    expect((await new AxeBuilder({ page }).include('.reader-info').analyze()).violations).toEqual(
      [],
    );
    await page.screenshot({ path: testInfo.outputPath('reader-info-mobile.png'), fullPage: true });
    const dash = await request.post(`${apiUrl}/api/v1/dashboards`, {
      headers,
      data: { name: 'Definição publicada' },
    });
    expect(dash.status()).toBe(201);
    dashboard = (await dash.json()).data.ulid;
    expect(
      (
        await request.patch(`${apiUrl}/api/v1/dashboards/${dashboard}`, {
          headers,
          data: { layout: { tabs: [], items: [{ widget, x: 0, y: 0, w: 12, h: 5 }] } },
        })
      ).ok(),
    ).toBe(true);
    expect(
      (
        await request.post(`${apiUrl}/api/v1/dashboards/${dashboard}/publish`, {
          headers,
          data: {},
        })
      ).ok(),
    ).toBe(true);
    const detail = (
      await (await request.get(`${apiUrl}/api/v1/widgets/${widget}`, { headers })).json()
    ).data;
    detail.spec.display.style.readerNotes.definition = 'Texto de rascunho ainda não publicado';
    expect(
      (
        await request.patch(`${apiUrl}/api/v1/widgets/${widget}`, {
          headers,
          data: { spec: detail.spec },
        })
      ).ok(),
    ).toBe(true);
    for (const channel of ['embed', 'public'] as const) {
      await page.setViewportSize({ width: 1440, height: 1000 });
      const minted = await request.post(
        `${apiUrl}/api/v1/dashboards/${dashboard}/${channel === 'embed' ? 'embed-token' : 'public-link'}`,
        { headers, data: channel === 'embed' ? { ttl: 300 } : {} },
      );
      expect(minted.ok()).toBe(true);
      const { token: readerToken } = (await minted.json()).data;
      if (channel === 'public') await page.goto(`/p/${readerToken}?lang=pt-BR`);
      else {
        await page.goto(
          `/embed-demo.html?dash=${dashboard}&token=${encodeURIComponent(readerToken)}`,
        );
        await page.getByRole('button', { name: 'Mount', exact: true }).click();
      }
      const root =
        channel === 'embed' ? page.frameLocator('iframe[title="mad-dash dashboard"]') : page;
      await root.getByRole('button', { name: 'Expandir', exact: true }).click();
      await root.getByText('Sobre esta análise', { exact: true }).click();
      await expect(root.getByText(definition, { exact: true })).toBeVisible();
      await expect(root.getByText(source, { exact: true })).toBeVisible();
      await expect(root.getByText('Texto de rascunho ainda não publicado')).toHaveCount(0);
      await expect(root.locator('.reader-info')).toContainText('Moeda (BRL)');
      await page.screenshot({
        path: testInfo.outputPath(`reader-info-${channel}.png`),
        fullPage: true,
        mask: channel === 'embed' ? [page.locator('input[name="token"]')] : [],
      });
    }
    expect(errors).toEqual([]);
  } finally {
    if (dashboard) {
      await request.delete(`${apiUrl}/api/v1/dashboards/${dashboard}/public-link`, { headers });
      await request.delete(`${apiUrl}/api/v1/dashboards/${dashboard}`, { headers });
    }
    if (widget) await request.delete(`${apiUrl}/api/v1/widgets/${widget}`, { headers });
  }
});
