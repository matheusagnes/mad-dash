import AxeBuilder from '@axe-core/playwright';
import { expect, test, type FrameLocator, type Page } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

const AXE = ['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'];

test('filters depend on others, change the charts and are remembered', async ({
  page,
  request,
}, testInfo) => {
  test.setTimeout(120_000);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const send = async (method: 'post' | 'patch', path: string, data: object) => {
    const response = await request[method](`/api/v1${path}`, { headers, data });
    expect(response.ok(), await response.text()).toBe(true);
    return (await response.json()).data;
  };
  const datasets = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
  const sales = datasets.find((one: { name: string }) => one.name === 'Sales').ulid;
  const widget = (name: string, query: object, type: string) =>
    send('post', '/widgets', {
      name,
      kind: 'model',
      datasetUlid: sales,
      spec: { query: { metrics: ['revenue'], ...query }, display: { type } },
    });
  const monthly = await widget(
    'Revenue in time',
    { dimensions: [{ field: 'order_date', bucket: 'month' }], orderBy: [{ ref: 'order_date' }] },
    'bar',
  );
  const cities = await widget('Revenue by city', { dimensions: ['city'] }, 'table');
  const large = await widget(
    'Very large cities',
    { dimensions: ['city'], filters: [{ field: 'revenue', op: '>', value: 1e12 }] },
    'table',
  );
  const other = await send('post', '/dashboards', { name: 'Where the link goes' });
  const dashboard = await send('post', '/dashboards', { name: 'Chained filters' });
  const path = `/dashboards/${dashboard.ulid}`;
  const bindings = {
    country: { target: 'field', field: 'country' },
    city: { target: 'field', field: 'city' },
  };
  const layout = (manualFilters: boolean) => ({
    tabs: [
      { id: 'a', title: 'Sales' },
      { id: 'b', title: 'More' },
    ],
    manualFilters,
    items: [
      {
        kind: 'text',
        id: 'note',
        x: 0,
        y: 0,
        w: 8,
        h: 2,
        variant: 'text',
        text: 'Sales of **{{country}}**',
      },
      {
        kind: 'text',
        id: 'link',
        x: 8,
        y: 0,
        w: 4,
        h: 2,
        variant: 'link',
        title: 'The rest',
        text: 'Another dashboard',
        dashboard: other.ulid,
      },
      { widget: large.ulid, x: 0, y: 2, w: 12, h: 4, style: { hideEmpty: true } },
      { widget: monthly.ulid, x: 0, y: 6, w: 6, h: 6 },
      { widget: cities.ulid, x: 6, y: 6, w: 6, h: 6 },
      {
        kind: 'text',
        id: 'second',
        x: 0,
        y: 0,
        w: 6,
        h: 2,
        variant: 'text',
        text: 'The other tab',
        tabId: 'b',
      },
      {
        kind: 'text',
        id: 'help',
        x: 6,
        y: 0,
        w: 6,
        h: 2,
        variant: 'link',
        title: 'Help',
        text: '',
        url: 'https://example.com/help',
        tabId: 'b',
      },
    ].map((item) => ({
      tabId: 'a',
      ...('widget' in item ? { bindings } : {}),
      ...item,
    })),
  });
  const source = (field: string, by?: object) => ({ dataset: sales, field, limit: 100, by });
  const shot = (name: string) =>
    page.screenshot({ path: testInfo.outputPath(`${name}.png`), animations: 'disabled' });

  try {
    await send('patch', path, {
      layout: layout(false),
      filters: [
        { key: 'country', label: 'Country', type: 'select', optionsSource: source('country') },
        {
          key: 'city',
          label: 'City',
          type: 'select',
          optionsSource: source('city', { country: 'country' }),
        },
        { key: 'by', label: 'Group by', type: 'period', options: ['week', 'month', 'year'] },
      ],
    });
    await send('post', `${path}/publish`, {});

    const read = async (root: Page | FrameLocator, channel: string) => {
      const country = root.getByLabel('Country', { exact: true });
      const city = root.getByLabel('City', { exact: true });
      const options = (select: typeof city) => select.getByRole('option').allTextContents();
      const rows = root.locator('.tbl tbody tr');
      await expect(rows.nth(3)).toBeVisible();
      await expect(root.getByText('Very large cities')).toHaveCount(0);
      // The options come after the rows.
      await expect(country.getByRole('option').nth(2)).toBeAttached();
      await expect(city.getByRole('option').nth(2)).toBeAttached();
      const all = await options(city);
      const [first, second] = (await options(country)).slice(1);

      await country.selectOption(first);
      await expect(root.getByText(`Sales of ${first}`)).toBeVisible();
      await expect.poll(async () => (await options(city)).length).toBeLessThan(all.length);
      const chosen = (await options(city))[1];
      await city.selectOption(chosen);
      await expect(rows).toHaveCount(1);
      await expect(rows.first()).toContainText(chosen);

      // The city is not in the other country, so it goes away with one round of questions.
      const asked: string[] = [];
      const listen = (one: { url: () => string }) => {
        if (one.url().includes('/render')) asked.push(one.url());
      };
      page.on('request', listen);
      await country.selectOption(second);
      await expect(root.getByText(`Sales of ${second}`)).toBeVisible();
      await expect(city).toHaveValue('');
      await expect(rows.nth(1)).toBeVisible();
      page.off('request', listen);
      expect(asked.length).toBeLessThanOrEqual(3);
      expect(asked.every((url) => !url.includes(encodeURIComponent(chosen)))).toBe(true);
      await shot(`${channel}-filters`);
    };

    await useEnglishLocale(page);
    await injectDemoSession(page, request);
    await page.goto(path);
    await read(page, 'studio');
    const scan = await new AxeBuilder({ page }).include('#main-content').withTags(AXE).analyze();
    expect(scan.violations).toEqual([]);

    const country = page.getByLabel('Country', { exact: true });
    const kept = await country.inputValue();
    const months = page.waitForResponse(
      (one) => one.url().includes(`${monthly.ulid}/render`) && one.url().includes('year'),
    );
    await Promise.all([
      page.waitForResponse((one) => one.url().includes('/chosen-filters') && one.ok()),
      page.getByRole('group', { name: 'Group by' }).getByRole('button', { name: 'Year' }).click(),
    ]);
    await months;
    await page.reload();
    await expect(country).toHaveValue(kept);
    await expect(page.getByRole('button', { name: 'Year' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await page.getByRole('button', { name: 'Full screen' }).click();
    await expect(page.getByRole('navigation', { name: 'Main navigation' })).toHaveCount(0);
    await expect(country).toBeHidden();
    await page.getByRole('combobox', { name: 'Change tabs by itself' }).click();
    await page.getByRole('option', { name: 'Change every 10s' }).click();
    await shot('studio-full-screen');
    await expect(page.getByText('The other tab')).toBeVisible({ timeout: 15_000 });
    await page.getByRole('button', { name: 'Exit' }).click();
    await expect(country).toBeVisible();

    await page.getByRole('button', { name: 'Back to default' }).click();
    await expect(country).toHaveValue('');
    await page.getByRole('tab', { name: 'Sales' }).click();
    await page.evaluate(() => document.documentElement.classList.add('dark'));
    await shot('studio-dark');
    await page.getByRole('link', { name: 'The rest' }).click();
    await expect(page.getByRole('heading', { name: 'Where the link goes' })).toBeVisible();

    const minted = await send('post', `${path}/embed-token`, {
      ttl: 300,
      allow: ['country', 'city', 'by'],
    });
    await page.goto(
      `/embed-demo.html?dash=${dashboard.ulid}&token=${encodeURIComponent(minted.token)}`,
    );
    await page.locator('select[name="locale"]').selectOption('en');
    await page.getByRole('button', { name: 'Mount', exact: true }).click();
    const frame = page.frameLocator('iframe[title="mad-dash dashboard"]');
    await read(frame, 'embed');
    await expect(frame.getByText('The rest')).toHaveCount(0);

    const link = await send('post', `${path}/public-link`, {});
    await page.goto(`/p/${link.token}?lang=en`);
    await read(page, 'public');
    await expect(page.getByText('The rest')).toHaveCount(0); // no visitor may open it
    await page.getByRole('tab', { name: 'More' }).click();
    await expect(page.getByRole('link', { name: 'Help' })).toHaveAttribute('rel', /noopener/);

    // Three changes, and only then one round of questions.
    await send('patch', path, { layout: layout(true) });
    await send('post', `${path}/publish`, {});
    await page.setViewportSize({ width: 390, height: 780 });
    await page.goto(`/p/${link.token}?lang=en`);
    await page.getByRole('button', { name: 'Filters' }).click();
    await expect(country).toHaveValue(''); // nothing is remembered here
    await expect(country.getByRole('option').nth(2)).toBeAttached();
    const second = (await country.getByRole('option').allTextContents())[2];
    let renders = 0;
    page.on('request', (one) => {
      if (one.url().includes('/render')) renders += 1;
    });
    await country.selectOption(second);
    await page.getByRole('group', { name: 'Group by' }).getByText('Year').click();
    await expect(page.getByText('2 filters not applied yet')).toBeVisible();
    await shot('public-phone-waiting');
    expect(renders).toBe(0);
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByText(`Sales of ${second}`)).toBeVisible();
    expect(renders).toBeLessThanOrEqual(3);
  } finally {
    for (const one of [dashboard, other]) {
      await request.delete(`/api/v1/dashboards/${one.ulid}`, { headers });
    }
    for (const one of [monthly, cities, large]) {
      await request.delete(`/api/v1/widgets/${one.ulid}`, { headers });
    }
  }
});

test('a question of the explorer is filtered after it is summarized', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  await page.goto('/explore');
  await page.getByRole('button', { name: /^Sales/ }).click();
  const add = async (step: string, field: string) => {
    await page.getByRole('button', { name: step, exact: true }).click();
    await page.getByRole('dialog').getByRole('combobox').first().click();
    await page.getByRole('option', { name: field, exact: true }).click();
  };
  const apply = () => page.getByRole('dialog').getByRole('button', { name: 'Apply' }).click();
  await add('Group', 'City');
  await apply();
  await add('Summarize', 'Revenue');
  await apply();
  const rows = page.locator('.tbl tbody tr');
  await expect(rows.nth(8)).toBeVisible();

  await page.getByRole('button', { name: 'Filter', exact: true }).click();
  await page.getByRole('dialog').getByRole('combobox').first().click();
  await expect(page.getByText('After summarizing')).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('explore-after.png') });
  await page.getByRole('option', { name: 'Revenue', exact: true }).click();
  await page.getByRole('dialog').getByRole('combobox').nth(1).click();
  await page.getByRole('option', { name: '>', exact: true }).click();
  await page.getByRole('dialog').getByLabel('Value').fill('10000');
  await apply();
  await expect(rows).toHaveCount(3);
  await page.reload();
  await expect(rows).toHaveCount(3);
});
