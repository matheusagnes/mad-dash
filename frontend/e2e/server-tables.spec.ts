import AxeBuilder from '@axe-core/playwright';
import { expect, test, type FrameLocator, type Page } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

/** 50,000 rows, whose highest value is in the middle of them. */
const SQL = `WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id + 1 FROM n WHERE id < 50000)
  SELECT id, CASE WHEN id % 5 = 0 THEN 'SP' ELSE 'RJ' END AS state, id * 7919 % 50021 AS total FROM n`;

test('a table of 50,000 rows is read by pages in the studio, a public link and an embed', async ({
  page,
  request,
}, testInfo) => {
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const send = async (method: 'post' | 'patch', path: string, data: object) => {
    const response = await request[method](`/api/v1${path}`, { headers, data });
    expect(response.ok(), await response.text()).toBe(true);
    return (await response.json()).data;
  };
  const sources = (await (await request.get('/api/v1/datasources', { headers })).json()).data;
  const source = (Array.isArray(sources) ? sources : sources.items)[0];
  const widget = await send('post', '/widgets', {
    name: 'Tickets',
    kind: 'sql',
    dataSourceUlid: source.ulid,
    spec: { sql: SQL, display: { type: 'table' } },
  });
  const dashboard = await send('post', '/dashboards', { name: 'Large tables' });
  try {
    await send('patch', `/dashboards/${dashboard.ulid}`, {
      layout: { tabs: [], items: [{ widget: widget.ulid, x: 0, y: 0, w: 12, h: 6 }] },
    });
    await send('post', `/dashboards/${dashboard.ulid}/publish`, {});

    const largest: number[] = [];
    page.on('response', async (response) => {
      if (response.url().includes('/render')) largest.push((await response.body()).length);
    });

    const read = async (root: Page | FrameLocator, channel: string) => {
      const rows = root.locator('.tbl tbody tr');
      const first = rows.first().locator('td');
      await expect(rows).toHaveCount(100);
      await expect(root.getByText('Rows 1 to 100')).toBeVisible();

      const total = root.getByRole('button', { name: 'total', exact: true });
      await total.click();
      await total.click();
      await expect(first.nth(2)).toHaveText('50,020');
      await root.getByRole('button', { name: 'Next page' }).click();
      await expect(first.nth(2)).toHaveText('49,920');

      await root.getByRole('button', { name: 'Options of the column state' }).click();
      const menu = root.getByRole('dialog', { name: 'Options of the column state' });
      await expect(menu.getByText('50,000')).toBeVisible();
      await page.screenshot({ path: testInfo.outputPath(`${channel}-menu.png`) });
      await menu.getByLabel('Value').fill('sp');
      await menu.getByRole('button', { name: 'Apply' }).click();
      await expect(root.getByText('Rows 1 to 100')).toBeVisible();
      await expect(first.nth(1)).toHaveText('SP');
      await page.screenshot({ path: testInfo.outputPath(`${channel}-table.png`) });
    };

    await useEnglishLocale(page);
    await injectDemoSession(page, request);
    await page.goto(`/dashboards/${dashboard.ulid}`);
    await read(page, 'studio');
    const scan = await new AxeBuilder({ page })
      .include('.cell-block')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .analyze();
    expect(scan.violations).toEqual([]);
    await page.evaluate(() => document.documentElement.classList.add('dark'));
    await page.getByRole('button', { name: 'Options of the column total' }).click();
    await expect(page.getByRole('dialog').getByText('10,000').first()).toBeVisible();
    await page.screenshot({ path: testInfo.outputPath('studio-dark.png') });
    await page.keyboard.press('Escape');

    const link = await send('post', `/dashboards/${dashboard.ulid}/public-link`, {});
    await page.setViewportSize({ width: 390, height: 780 });
    await page.goto(`/p/${link.token}?lang=en`);
    await read(page, 'public');

    await page.setViewportSize({ width: 1280, height: 720 });
    const minted = await send('post', `/dashboards/${dashboard.ulid}/embed-token`, { ttl: 300 });
    await page.goto(
      `/embed-demo.html?dash=${dashboard.ulid}&token=${encodeURIComponent(minted.token)}`,
    );
    await page.locator('select[name="locale"]').selectOption('en');
    await page.getByRole('button', { name: 'Mount', exact: true }).click();
    await read(page.frameLocator('iframe[title="mad-dash dashboard"]'), 'embed');

    // No answer had more than a page of rows in it.
    expect(Math.max(...largest)).toBeLessThan(30_000);
  } finally {
    await request.delete(`/api/v1/dashboards/${dashboard.ulid}`, { headers });
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
  }
});
