import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a period goal survives editing, export, mobile reading and frozen public/embed snapshots', async ({
  page,
  request,
}, testInfo) => {
  test.setTimeout(90_000);
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const datasets = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
  const source = datasets.find((item: { name: string }) => item.name === 'Sales');
  expect(source).toBeTruthy();
  const model = await request.post('/api/v1/datasets', {
    headers,
    data: {
      name: `Period goal fixture ${Date.now()}`,
      dataSourceUlid: source.dataSource.ulid,
      definition: {
        base: 'sql',
        sql: "SELECT '2026-07-31 23:59:59' AS recorded_at, 999 AS total UNION ALL SELECT '2026-08-01 00:00:00', 120 UNION ALL SELECT '2026-08-31 23:59:59.999999', 80 UNION ALL SELECT '2026-09-01 00:00:00', 500",
        fields: [
          { name: 'recorded_at', column: 'recorded_at', type: 'datetime' },
          { name: 'total', column: 'total', type: 'number' },
        ],
        metrics: [{ name: 'revenue', agg: 'sum', field: 'total' }],
      },
    },
  });
  expect(model.status()).toBe(201);
  const dataset = (await model.json()).data;
  const date = dataset.definition.fields.find((field: { type: string }) =>
    ['date', 'datetime'].includes(field.type),
  );
  const created = await request.post('/api/v1/widgets', {
    headers,
    data: {
      name: `Period goal journey ${Date.now()}`,
      kind: 'model',
      datasetUlid: dataset.ulid,
      spec: {
        query: { dimensions: [], metrics: ['revenue'], filters: [] },
        params: [],
        display: { type: 'kpis', style: {} },
      },
    },
  });
  expect(created.status()).toBe(201);
  const widget = (await created.json()).data;
  let board: string | undefined;
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text());
  });
  try {
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto(`/widgets/${widget.ulid}/edit`);
    await expect(page.getByText('Query fields', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Set a period goal' }).click();
    await page.getByLabel('Date defining the period').selectOption(date.name);
    await page.getByLabel('Goal start').fill('2026-08-01');
    await page.getByLabel('Goal end').fill('2026-08-31');
    await page.getByLabel('Goal amount').fill('250');
    await page.getByRole('button', { name: 'Apply goal' }).click();
    const caption = page.locator('.block-goal-context');
    await expect(caption).toContainText('Goal period: 2026-08-01 to 2026-08-31');
    await expect(caption).toContainText('200 of 250');
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText('Changes saved', { exact: true })).toBeVisible();
    await page.reload();
    await expect(page.getByLabel('Goal amount')).toHaveValue('250');
    await expect(page.getByLabel('Date defining the period')).toHaveValue(date.name);
    const persisted = (
      await (await request.get(`/api/v1/widgets/${widget.ulid}`, { headers })).json()
    ).data;
    expect(persisted.spec.goal).toEqual({
      field: date.name,
      from: '2026-08-01',
      to: '2026-08-31',
      target: 250,
    });
    const rendered = (
      await (await request.get(`/api/v1/widgets/${widget.ulid}/render`, { headers })).json()
    ).data.block;
    expect(rendered.max).toBe(250);
    expect(rendered.value).toBe(200);

    await page.goto(`/widgets/${widget.ulid}`);
    await expect(caption).toContainText('2026-08-31');
    // Exercise the real export helper/canvas and retain the generated image for visual review.
    const png = await page.evaluate(async () => {
      const { chartToPng } = await import('/src/shared/export/png.ts');
      return chartToPng(document.querySelector('.block-chart'));
    });
    expect(png).toMatch(/^data:image\/png;base64,/);
    const { writeFile } = await import('node:fs/promises');
    await writeFile(
      testInfo.outputPath('period-goal-export.png'),
      Buffer.from(png!.split(',')[1], 'base64'),
    );
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(caption).toContainText('of goal');
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
    await page.screenshot({ path: testInfo.outputPath('period-goal-mobile.png'), fullPage: true });
    await page.getByText('Read result as a table', { exact: true }).click();
    await expect(page.getByRole('table')).toContainText('2026-08-31');

    const dashboard = await request.post('/api/v1/dashboards', {
      headers,
      data: { name: `Period goal board ${Date.now()}` },
    });
    expect(dashboard.status()).toBe(201);
    board = (await dashboard.json()).data.ulid;
    expect(
      (
        await request.patch(`/api/v1/dashboards/${board}`, {
          headers,
          data: { layout: { tabs: [], items: [{ widget: widget.ulid, x: 0, y: 0, w: 12, h: 6 }] } },
        })
      ).ok(),
    ).toBe(true);
    expect((await request.post(`/api/v1/dashboards/${board}/publish`, { headers })).ok()).toBe(
      true,
    );
    const publicLink = await request.post(`/api/v1/dashboards/${board}/public-link`, { headers });
    expect(publicLink.status()).toBe(201);
    const publicToken = (await publicLink.json()).data.token;
    const embed = await request.post(`/api/v1/dashboards/${board}/embed-token`, {
      headers,
      data: { ttl: 300 },
    });
    expect(embed.status()).toBe(201);
    const embedToken = (await embed.json()).data.token;
    // The live draft changes; both distributed channels must keep the published goal.
    const edited = {
      ...persisted.spec,
      goal: { ...persisted.spec.goal, to: '2026-09-30', from: '2026-09-01', target: 600 },
    };
    expect(
      (
        await request.patch(`/api/v1/widgets/${widget.ulid}`, { headers, data: { spec: edited } })
      ).ok(),
    ).toBe(true);
    await page.goto(`/p/${publicToken}`);
    await expect(caption).toContainText('2026-08-31');
    await expect(caption).not.toContainText('2026-09-30');
    await expect(caption).toContainText(/200 (of|de) 250/);
    await page.goto(`/embed-demo.html?dash=${board}&token=${encodeURIComponent(embedToken)}`);
    await page.getByRole('button', { name: 'Mount' }).click();
    const embedded = page.frameLocator('iframe[title="mad-dash dashboard"]');
    await expect(embedded.locator('.block-goal-context')).toContainText('2026-08-31');
    await expect(embedded.locator('.block-goal-context')).not.toContainText('2026-09-30');
    await expect(embedded.locator('.block-goal-context')).toContainText('200');
    await expect(embedded.locator('.block-goal-context')).toContainText('250');

    await page.goto(`/widgets/${widget.ulid}/edit`);
    await expect(page.getByLabel('Goal end')).toHaveValue('2026-09-30');
    await expect(caption).toContainText('500 of 600');
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
    await page.screenshot({
      path: testInfo.outputPath('period-goal-editor-mobile.png'),
      fullPage: true,
    });
    const goalForm = page.getByRole('region', { name: 'Period goal', exact: true });
    await goalForm.scrollIntoViewIfNeeded();
    await page.getByLabel('Goal amount').fill('650');
    await page.getByRole('button', { name: 'Apply goal' }).click();
    await expect(caption).toContainText('500 of 650');
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
    await goalForm.screenshot({ path: testInfo.outputPath('period-goal-form-mobile.png') });
    await page.getByRole('button', { name: 'Remove goal and period' }).click();
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText('Changes saved', { exact: true })).toBeVisible();
    expect(
      (await (await request.get(`/api/v1/widgets/${widget.ulid}`, { headers })).json()).data.spec
        .goal,
    ).toBeUndefined();
    expect(errors).toEqual([]);
  } finally {
    if (board) await request.delete(`/api/v1/dashboards/${board}`, { headers });
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
    await request.delete(`/api/v1/datasets/${dataset.ulid}`, { headers });
  }
});
