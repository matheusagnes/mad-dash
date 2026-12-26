import AxeBuilder from '@axe-core/playwright';
import { expect, test, type FrameLocator, type Page } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

/** What the server should compute for "last 30 days", in UTC like the demo organization. */
const day = (ago: number) =>
  new Date(Date.now() - ago * 86_400_000).toLocaleDateString('en', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    timeZone: 'UTC',
  });

test('one date picker reads the same days in the studio, a public link and an embed', async ({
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
  const sales = (Array.isArray(sources) ? sources : sources.items)[0];
  // The card says the days it was given, so the test reads what the server computed.
  const widget = await send('post', '/widgets', {
    name: 'Days read',
    kind: 'sql',
    dataSourceUlid: sales.ulid,
    spec: {
      sql: 'SELECT :when_from AS first_day, :when_to AS last_day',
      params: [{ name: 'when', type: 'date_range' }],
      display: { type: 'table' },
    },
  });
  const dashboard = await send('post', '/dashboards', { name: 'Periods' });
  try {
    await send('patch', `/dashboards/${dashboard.ulid}`, {
      layout: { tabs: [], items: [{ widget: widget.ulid, x: 0, y: 0, w: 12, h: 4 }] },
      filters: [{ key: 'when', label: 'When', type: 'date_range', default: 'last-30-days' }],
    });
    await send('post', `/dashboards/${dashboard.ulid}/publish`, {});

    const reads = async (root: Page | FrameLocator, first: string, last: string) => {
      // The first cell of a row also has the button that opens the record.
      await expect(
        root.getByRole('cell', { name: new RegExp(`^${first}( Open record 1)?$`) }).first(),
      ).toBeVisible();
      await expect(root.getByRole('cell', { name: last, exact: true }).first()).toBeVisible();
    };
    const choose = async (root: Page | FrameLocator, channel: string) => {
      const trigger = root.getByRole('button', { name: /^When: / });
      await expect(trigger).toHaveText('Last 30 days');
      await reads(root, day(30), day(1));
      await trigger.focus();
      await page.keyboard.press('Enter');
      const panel = root.getByRole('dialog', { name: 'When', exact: true });
      await panel.getByLabel('How many', { exact: true }).fill('7');
      await panel.getByLabel('Include today').check();
      await panel.getByLabel('How many ago').fill('3');
      await page.screenshot({ path: testInfo.outputPath(`${channel}-picker.png`) });
      await panel.getByRole('button', { name: 'Apply', exact: true }).click();
      await expect(trigger).toBeFocused();
      await reads(root, day(9), day(3));
      return { trigger, panel };
    };

    await useEnglishLocale(page);
    await injectDemoSession(page, request);
    await page.goto(`/dashboards/${dashboard.ulid}`);
    const studio = await choose(page, 'studio');
    await studio.trigger.click();
    const axe = await new AxeBuilder({ page })
      .include('.pp-panel')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .analyze();
    expect(axe.violations).toEqual([]);
    await page.evaluate(() => document.documentElement.classList.add('dark'));
    await page.screenshot({ path: testInfo.outputPath('studio-picker-dark.png') });
    await page.keyboard.press('Escape');
    await expect(studio.panel).toHaveCount(0);

    await page.setViewportSize({ width: 390, height: 844 });

    const link = await send('post', `/dashboards/${dashboard.ulid}/public-link`, {});
    await page.goto(`/p/${link.token}?lang=en`);
    await page.getByRole('button', { name: 'Filters', exact: true }).click();
    const visitor = await choose(page, 'public-phone');
    await visitor.trigger.click();
    const box = (await visitor.panel.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(390);
    expect(box.y + box.height).toBeLessThanOrEqual(844);

    await page.setViewportSize({ width: 1280, height: 720 });
    const minted = await send('post', `/dashboards/${dashboard.ulid}/embed-token`, {
      ttl: 300,
      allow: ['when'],
    });
    await page.goto(
      `/embed-demo.html?dash=${dashboard.ulid}&token=${encodeURIComponent(minted.token)}`,
    );
    await page.locator('select[name="locale"]').selectOption('en');
    await page.getByRole('button', { name: 'Mount', exact: true }).click();
    await choose(page.frameLocator('iframe[title="mad-dash dashboard"]'), 'embed');
  } finally {
    await request.delete(`/api/v1/dashboards/${dashboard.ulid}`, { headers });
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
  }
});
