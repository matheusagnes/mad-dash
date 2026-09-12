import { expect, test } from '@playwright/test';

test('automatic category colors agree across Studio, embed and public readers', async ({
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
  const widgets: string[] = [];
  let dashboard: string | undefined;
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  try {
    for (const [name, type, clause] of [
      ['Vendedores · ordem crescente', 'bar', 'GROUP BY seller ORDER BY seller ASC'],
      ['Vendedores · ordem inversa', 'donut', 'GROUP BY seller ORDER BY seller DESC'],
      ['Vendedor · subconjunto', 'bar', "WHERE seller = 'Bruno' GROUP BY seller"],
    ]) {
      const result = await request.post(`${apiUrl}/api/v1/widgets`, {
        headers,
        data: {
          name,
          kind: 'sql',
          dataSourceUlid: sources[0].ulid,
          spec: {
            sql: `SELECT seller, SUM(total) AS revenue FROM orders ${clause}`,
            params: [],
            map: { labelCol: 'seller', valueCol: 'revenue' },
            display: { type, style: {} },
          },
        },
      });
      expect(result.status()).toBe(201);
      widgets.push((await result.json()).data.ulid);
    }
    const created = await request.post(`${apiUrl}/api/v1/dashboards`, {
      headers,
      data: { name: 'Cores consistentes · verificação' },
    });
    expect(created.status()).toBe(201);
    dashboard = (await created.json()).data.ulid;
    expect(
      (
        await request.patch(`${apiUrl}/api/v1/dashboards/${dashboard}`, {
          headers,
          data: {
            layout: {
              tabs: [],
              items: widgets.map((widget, i) => ({ widget, x: i * 4, y: 0, w: 4, h: 5 })),
            },
          },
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
    await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
    await page.setViewportSize({ width: 1440, height: 1000 });
    for (const channel of ['studio', 'embed', 'public'] as const) {
      if (channel === 'studio') await page.goto(`/dashboards/${dashboard}`);
      else {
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
      }
      const root =
        channel === 'embed' ? page.frameLocator('iframe[title="mad-dash dashboard"]') : page;
      const charts = root.locator('.echart');
      await expect(charts).toHaveCount(3);
      for (let index = 0; index < 3; index++) {
        await expect(charts.nth(index).locator('svg')).toBeVisible();
        await expect
          .poll(() =>
            charts.nth(index).evaluate((element) => {
              const css = getComputedStyle(element.ownerDocument.documentElement);
              const palette = Array.from({ length: 6 }, (_, i) =>
                css
                  .getPropertyValue(`--c-${i + 1}`)
                  .trim()
                  .toLowerCase(),
              );
              return Array.from(element.querySelectorAll('svg path[fill]'))
                .map((path) => palette.indexOf((path.getAttribute('fill') ?? '').toLowerCase()) + 1)
                .filter((slot) => slot > 0);
            }),
          )
          .toEqual(index === 0 ? [6, 2, 3] : index === 2 ? [2] : expect.arrayContaining([3, 2, 6]));
      }
      await page.screenshot({
        path: testInfo.outputPath(`category-colors-${channel}.png`),
        fullPage: true,
        mask: channel === 'embed' ? [page.locator('input[name="token"]')] : [],
      });
      // Re-resolving theme tokens must preserve the category's slot.
      await charts
        .first()
        .evaluate((element) =>
          element.ownerDocument.documentElement.setAttribute('data-theme', 'dark'),
        );
      await expect
        .poll(() =>
          charts.nth(2).evaluate((element) => {
            const expected = getComputedStyle(element.ownerDocument.documentElement)
              .getPropertyValue('--c-2')
              .trim()
              .toLowerCase();
            return Array.from(element.querySelectorAll('svg path[fill]')).some(
              (path) => path.getAttribute('fill')?.toLowerCase() === expected,
            );
          }),
        )
        .toBe(true);
    }
    expect(errors).toEqual([]);
  } finally {
    if (dashboard) {
      await request.delete(`${apiUrl}/api/v1/dashboards/${dashboard}/public-link`, { headers });
      await request.delete(`${apiUrl}/api/v1/dashboards/${dashboard}`, { headers });
    }
    for (const widget of widgets)
      await request.delete(`${apiUrl}/api/v1/widgets/${widget}`, { headers });
  }
});
