import { expect, test } from '@playwright/test';
import { encodeQuestion } from '../src/features/explore/lib/url-state';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

for (const bindingTarget of ['param', 'field'] as const) {
  test(`keyboard ${bindingTarget} bindings filter real table/pivot results and preserve exploration focus`, async ({
    page,
    request,
  }, testInfo) => {
    await useEnglishLocale(page);
    await injectDemoSession(page, request);
    const headers = { Authorization: `Bearer ${await demoToken(request)}` };
    const models = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
    const dataset = models.find((entry: { name: string }) => entry.name === 'Sales');
    const created: string[] = [];
    let board: string | undefined;
    try {
      for (const kind of ['model', 'pivot']) {
        const response = await request.post('/api/v1/widgets', {
          headers,
          data: {
            name: `Keyboard ${kind} ${Date.now()}`,
            kind,
            datasetUlid: dataset.ulid,
            spec:
              kind === 'model'
                ? {
                    query: {
                      dimensions: [{ field: 'country' }],
                      metrics: ['revenue'],
                      filters:
                        bindingTarget === 'param'
                          ? [{ field: 'country', op: '=', param: 'country_code' }]
                          : [],
                      orderBy: [{ ref: 'country', dir: 'asc' }],
                    },
                    params:
                      bindingTarget === 'param'
                        ? [
                            {
                              name: 'country_code',
                              label: 'Country',
                              kind: 'search',
                              type: 'string',
                              required: false,
                            },
                          ]
                        : [],
                    map: {},
                    display: {
                      type: 'table',
                      drill: { enabled: true, mode: 'filter', emit: [{ from: 'country' }] },
                    },
                  }
                : {
                    params:
                      bindingTarget === 'param'
                        ? [
                            {
                              name: 'country_code',
                              label: 'Country',
                              kind: 'search',
                              type: 'string',
                              required: false,
                            },
                          ]
                        : [],
                    pivot: {
                      rows: [{ field: 'country' }],
                      cols: [{ field: 'order_date', bucket: 'quarter' }],
                      values: [{ metric: 'revenue' }],
                      filters:
                        bindingTarget === 'param'
                          ? [{ field: 'country', op: '=', param: 'country_code' }]
                          : [],
                    },
                    display: {
                      drill: { enabled: true, mode: 'filter', emit: [{ from: 'country' }] },
                    },
                  },
          },
        });
        expect(response.status(), JSON.stringify(await response.json())).toBe(201);
        created.push((await response.json()).data.ulid);
      }
      const response = await request.post('/api/v1/dashboards', {
        headers,
        data: { name: `Keyboard drill ${Date.now()}` },
      });
      expect(response.status()).toBe(201);
      board = (await response.json()).data.ulid;
      expect(
        (
          await request.patch(`/api/v1/dashboards/${board}`, {
            headers,
            data: {
              filters: [{ key: 'country', label: 'Country', type: 'text' }],
              layout: {
                tabs: [],
                items: created.map((widget, i) => ({
                  widget,
                  x: 0,
                  y: i * 4,
                  w: 12,
                  h: 4,
                  bindings: {
                    country:
                      bindingTarget === 'field'
                        ? { target: 'field', field: 'country' }
                        : { target: 'param', param: 'country_code' },
                  },
                })),
              },
            },
          })
        ).ok(),
      ).toBe(true);
      expect(
        (await request.post(`/api/v1/dashboards/${board}/publish`, { headers, data: {} })).ok(),
      ).toBe(true);
      await page.goto(`/dashboards/${board}`);
      const table = page.locator('.tbl-scroll');
      const brazil = table.getByRole('button', { name: /· BR ·/ });
      await brazil.focus();
      await page.keyboard.press('Enter');
      await expect(page.getByLabel('Country', { exact: true })).toHaveValue('BR');
      await expect(table.locator('tbody tr')).toHaveCount(1);
      await expect(table.getByRole('button', { name: /· BR ·/ })).toBeVisible();
      await table.screenshot({ path: testInfo.outputPath('keyboard-table.png') });
      // Reload drops unsaved reading filters; use a pivot cell on a phone next.
      await page.reload();
      await page.setViewportSize({ width: 390, height: 844 });
      const pivot = page.locator('.pvt-scroll');
      const argentina = pivot.getByRole('button', { name: /^Explore data: AR ·/ }).first();
      await argentina.focus();
      await page.keyboard.press('Space');
      await expect(page.getByLabel('Country', { exact: true })).toHaveValue('AR');
      await expect(pivot.locator('tbody tr')).toHaveCount(1);
      await expect(table.locator('tbody tr')).toHaveCount(1);
      await pivot.screenshot({ path: testInfo.outputPath('keyboard-pivot-mobile.png') });

      const question = encodeQuestion({
        source: { kind: 'dataset', datasetUlid: dataset.ulid, dataSourceUlid: null, table: null },
        viz: 'table',
        steps: [
          { id: 'group', kind: 'group', field: 'country' },
          { id: 'metric', kind: 'aggregate', metric: 'revenue' },
        ],
      });
      await page.goto(`/explore?q=${question}`);
      const source = page.locator('.tbl').getByRole('button', { name: /· BR ·/ });
      await source.focus();
      await page.keyboard.press('Enter');
      const filter = page.getByRole('button', { name: 'Filter by this', exact: true });
      await expect(filter).toBeFocused();
      await page.keyboard.press('Escape');
      await expect(source).toBeFocused();
      await page.keyboard.press('Space');
      await expect(filter).toBeFocused();
      await page.keyboard.press('Tab');
      const detail = page.getByRole('button', { name: 'See detail', exact: true });
      await expect(detail).toBeFocused();
      const detailResponse = page.waitForResponse(
        (response) =>
          response.url().endsWith('/api/v1/widgets/preview') &&
          response.request().method() === 'POST' &&
          response.ok(),
      );
      await page.keyboard.press('Enter');
      const detailPayload = await (await detailResponse).json();
      expect(detailPayload.data.block.type).toBe('table');
      expect(detailPayload.data.block.rows.length).toBeGreaterThan(1);
      expect(
        detailPayload.data.block.rows.every((row: { country: string }) => row.country === 'BR'),
      ).toBe(true);
      await expect(detail).toHaveCount(0);
      await expect(page.locator('.md-blocks[tabindex="-1"]')).toBeFocused();
      await expect(page.locator('.tbl tbody tr').first()).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
      await page.setViewportSize({ width: 1280, height: 900 });
      const publicLink = await request.post(`/api/v1/dashboards/${board}/public-link`, {
        headers,
        data: {},
      });
      expect(publicLink.status()).toBe(201);
      const publicToken = (await publicLink.json()).data.token;
      await page.goto(`/p/${publicToken}`);
      await page.getByLabel('Country', { exact: true }).fill('BR');
      await page.getByLabel('Country', { exact: true }).press('Enter');
      await expect(page.locator('.tbl tbody tr')).toHaveCount(1);
      await expect(page.locator('.tbl tbody tr')).toContainText('BR');
      await expect(page.locator('.pvt tbody tr')).toHaveCount(1);
      await page.getByLabel('Country', { exact: true }).fill('__missing_country__');
      await page.getByLabel('Country', { exact: true }).press('Enter');
      await expect(page.locator('.tbl tbody tr')).toHaveCount(0);
      // A different nonempty selection must also leave the preceding cache entry.
      await page.getByLabel('Country', { exact: true }).fill('AR');
      await page.getByLabel('Country', { exact: true }).press('Enter');
      await expect(page.locator('.tbl tbody tr')).toHaveCount(1);
      await expect(page.locator('.tbl tbody tr')).toContainText('AR');
      await page
        .locator('.tbl-scroll')
        .screenshot({ path: testInfo.outputPath('public-field-filter.png') });
      const minted = await request.post(`/api/v1/dashboards/${board}/embed-token`, {
        headers,
        data: { ttl: 300, allow: ['country'] },
      });
      expect(minted.status()).toBe(201);
      const token = (await minted.json()).data.token;
      await page.goto(`/embed-demo.html?dash=${board}&token=${encodeURIComponent(token)}`);
      await page.getByRole('button', { name: 'Mount', exact: true }).click();
      const embedded = page.frameLocator('iframe[title="mad-dash dashboard"]');
      await embedded.getByLabel('Country', { exact: true }).fill('BR');
      await embedded.getByLabel('Country', { exact: true }).press('Enter');
      await expect(embedded.locator('.tbl tbody tr')).toHaveCount(1);
      await expect(embedded.locator('.tbl tbody tr')).toContainText('BR');
      await expect(embedded.locator('.pvt tbody tr')).toHaveCount(1);
      await embedded
        .locator('.tbl-scroll')
        .screenshot({ path: testInfo.outputPath('embed-field-filter.png') });
      const locked = await request.post(`/api/v1/dashboards/${board}/embed-token`, {
        headers,
        data: {
          ttl: 300,
          params: { [bindingTarget === 'param' ? 'country_code' : 'country']: 'AR' },
          allow: ['country'],
        },
      });
      expect(locked.status()).toBe(201);
      const lockedToken = (await locked.json()).data.token;
      await page.getByPlaceholder('paste embed JWT').fill(lockedToken);
      await page.getByRole('button', { name: 'Send host:token', exact: true }).click();
      await expect(embedded.locator('.efb-chip')).toContainText('AR');
      await expect(embedded.locator('.tbl tbody tr')).toHaveCount(1);
      await expect(embedded.locator('.tbl tbody tr')).toContainText('AR');
      await expect(embedded.getByLabel('Country', { exact: true })).toHaveCount(0);
      await expect(embedded.locator('.data-action')).toHaveCount(0);
      const readonly = await request.post(`/api/v1/dashboards/${board}/embed-token`, {
        headers,
        data: { ttl: 300 },
      });
      expect(readonly.status()).toBe(201);
      await page.getByPlaceholder('paste embed JWT').fill((await readonly.json()).data.token);
      await page.getByRole('button', { name: 'Send host:token', exact: true }).click();
      await expect(embedded.locator('.tbl tbody tr')).toHaveCount(5);
      await expect(embedded.getByLabel('Country', { exact: true })).toHaveCount(0);
      await expect(embedded.locator('.data-action')).toHaveCount(0);
      await page
        .locator('iframe[title="mad-dash dashboard"]')
        .screenshot({ path: testInfo.outputPath('embed-read-only-scope.png') });
      // Restoring allow[] restores real keyboard actions in the same iframe.
      await page.getByPlaceholder('paste embed JWT').fill(token);
      await page.getByRole('button', { name: 'Send host:token', exact: true }).click();
      await expect(embedded.getByLabel('Country', { exact: true })).toBeVisible();
      await embedded
        .locator('.tbl')
        .getByRole('button', { name: /· BR ·/ })
        .press('Enter');
      await expect(embedded.locator('.tbl tbody tr')).toHaveCount(1);
      await expect(embedded.locator('.tbl tbody tr')).toContainText('BR');
    } finally {
      if (board) await request.delete(`/api/v1/dashboards/${board}`, { headers });
      for (const widget of created) await request.delete(`/api/v1/widgets/${widget}`, { headers });
    }
  });
}
