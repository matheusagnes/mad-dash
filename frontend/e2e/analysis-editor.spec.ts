import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

for (const [kind, sourceName] of [
  ['sql', 'Revenue by month'],
  ['model', 'Revenue by country (model)'],
] as const) {
  test(`${kind} analysis preserves edits across inspector tasks and saves a real preview`, async ({
    page,
    request,
  }, testInfo) => {
    await useEnglishLocale(page);
    await injectDemoSession(page, request);
    const headers = { Authorization: `Bearer ${await demoToken(request)}` };
    const list = await request.get('/api/v1/widgets', { headers });
    expect(list.ok()).toBe(true);
    const source = (await list.json()).data.find(
      (widget: { name: string }) => widget.name === sourceName,
    );
    expect(source).toBeTruthy();
    const detail = (await (await request.get(`/api/v1/widgets/${source.ulid}`, { headers })).json())
      .data;
    const saved = await request.post('/api/v1/widgets', {
      headers,
      data: {
        name: `Editor review ${kind} ${Date.now()}`,
        kind,
        dataSourceUlid: detail.dataSource.ulid,
        ...(detail.dataset ? { datasetUlid: detail.dataset.ulid } : {}),
        spec: detail.spec,
      },
    });
    expect(saved.status()).toBe(201);
    const id = (await saved.json()).data.ulid;
    const errors: string[] = [];
    page.on('pageerror', (error) => errors.push(error.message));
    try {
      await page.setViewportSize({ width: 1440, height: 1000 });
      await page.goto(`/widgets/${id}/edit`);
      const inspector = page.getByRole('complementary', { name: 'Configure analysis' });
      await expect(inspector).toBeVisible();
      await expect(page.getByText('Changes saved', { exact: true })).toBeVisible();
      expect(await page.getByRole('radio').count()).toBeLessThanOrEqual(4);
      await inspector.getByRole('tab', { name: 'Visual', exact: true }).click();
      await inspector.getByLabel('Title', { exact: true }).fill('Result reviewed by the team');
      await expect(inspector.getByLabel('Row limit')).not.toBeVisible();
      await inspector.getByText('More visualization options', { exact: true }).click();
      await expect(inspector.getByLabel('Row limit')).toBeVisible();
      await inspector.getByRole('tab', { name: 'Interactions', exact: true }).click();
      await inspector.getByRole('tab', { name: 'Visual', exact: true }).click();
      await expect(inspector.getByLabel('Title', { exact: true })).toHaveValue(
        'Result reviewed by the team',
      );
      await page.getByRole('button', { name: 'Save', exact: true }).click();
      await expect(page.getByText('Changes saved', { exact: true })).toBeVisible();
      const persisted = (await (await request.get(`/api/v1/widgets/${id}`, { headers })).json())
        .data;
      expect(persisted.spec.display.style.title).toBe('Result reviewed by the team');
      await page.screenshot({ path: testInfo.outputPath(`${kind}-editor.png`), fullPage: true });
      await page.setViewportSize({ width: 390, height: 844 });
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
      ).toBe(true);
      expect(errors).toEqual([]);
      await page.goto(`/widgets/${id}`);
      await expect(page.getByRole('heading', { name: persisted.name })).toBeVisible();
      await expect(page.getByRole('region', { name: 'Visualization' })).toBeVisible();
      await expect(page.getByText(/Result calculated at/)).toBeVisible();
      await page.getByText('Read result as a table', { exact: true }).click();
      await expect(page.getByRole('table')).toBeVisible();
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
      ).toBe(true);
    } finally {
      await request.delete(`/api/v1/widgets/${id}`, { headers });
    }
  });
}

test('a viewer opens real saved results without authoring controls or an authoring spec', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  const ownerHeaders = { Authorization: `Bearer ${await demoToken(request)}` };
  const email = `reader-${Date.now()}@example.test`;
  const registration = await request.post('/api/v1/auth/register', {
    data: {
      name: 'Reader review',
      email,
      password: 'Reader-review-2026!',
      password_confirmation: 'Reader-review-2026!',
      organizationName: 'Reader test account',
    },
  });
  expect(registration.status()).toBe(201);
  const { token, user } = (await registration.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  const organization = (
    await (await request.get('/api/v1/organizations/current', { headers: ownerHeaders })).json()
  ).data;
  const membership = await request.post('/api/v1/organizations/members', {
    headers: ownerHeaders,
    data: { email, role: 'viewer' },
  });
  expect(membership.status()).toBe(201);
  try {
    expect(
      (
        await request.post('/api/v1/organizations/switch', {
          headers,
          data: { organization: organization.ulid },
        })
      ).ok(),
    ).toBe(true);
    await request.post('/api/v1/onboarding/skip', { headers });
    const widgets = (await (await request.get('/api/v1/widgets', { headers })).json()).data;
    const widget = widgets.find((entry: { name: string }) => entry.name === 'Revenue by month');
    expect(widget).toBeTruthy();
    const safeDetail = (
      await (await request.get(`/api/v1/widgets/${widget.ulid}`, { headers })).json()
    ).data;
    expect(safeDetail.spec).toBeUndefined();
    await page.addInitScript((value: string) => {
      window.sessionStorage.setItem('md.session.token', value);
    }, token);
    await page.goto('/widgets');
    await expect(page.getByRole('link', { name: widget.name, exact: true })).toHaveAttribute(
      'href',
      `/widgets/${widget.ulid}`,
    );
    await expect(page.getByRole('button', { name: 'New analysis', exact: true })).toHaveCount(0);
    await page.getByRole('link', { name: widget.name, exact: true }).click();
    await expect(page.getByRole('region', { name: 'Visualization' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Edit analysis' })).toHaveCount(0);
    await expect(page.getByText(/Result calculated at/)).toBeVisible();
    await page.goto(`/widgets/${widget.ulid}/edit`);
    await expect(page).toHaveURL(new RegExp(`/widgets/${widget.ulid}$`));
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByText('Read result as a table', { exact: true }).click();
    await expect(page.getByRole('table')).toBeVisible();
    await expect(page.getByRole('row')).not.toHaveCount(1);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBe(true);
    await page.screenshot({ path: testInfo.outputPath('reader-mobile.png'), fullPage: true });

    // Connection bookmarks remain useful for readers; none of these screens
    // should mount editor panels or issue requests that the API will refuse.
    const forbidden: string[] = [];
    page.on('response', (response) => {
      if (response.url().includes('/api/v1/') && response.status() === 403) {
        forbidden.push(response.url());
      }
    });
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.getByRole('button', { name: 'Collapse menu' }).click();
    const dataMenu = page.getByRole('button', { name: 'Data', exact: true });
    await dataMenu.focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('menuitem', { name: 'Models', exact: true })).toBeVisible();
    await page.getByRole('menuitem', { name: 'Connections', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Connections', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Upload spreadsheet' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'New connection' })).toHaveCount(0);
    const connections = (await (await request.get('/api/v1/datasources', { headers })).json()).data;
    const connection = connections.find(
      (entry: { ulid: string }) => entry.ulid === widget.dataSource.ulid,
    );
    expect(connection).toBeTruthy();
    await page.getByRole('link').filter({ hasText: connection.name }).click();
    await expect(page.getByRole('heading', { name: connection.name, exact: true })).toBeVisible();
    await expect(page.getByPlaceholder('Filter tables and columns')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Delete', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Save changes', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: /Analyze.*table|Analyze table/ })).toHaveCount(0);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByPlaceholder('Filter tables and columns').fill('orders');
    await expect(page.getByRole('button', { name: /orders/ })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({
      path: testInfo.outputPath('connection-reader-mobile.png'),
      fullPage: true,
    });
    await page.goto('/connections/new');
    await expect(page).toHaveURL(/\/connections$/);

    const models = (await (await request.get('/api/v1/datasets', { headers })).json()).data;
    const model = models.find((entry: { name: string }) => entry.name === 'Sales');
    expect(model).toBeTruthy();
    await page.goto('/models');
    await expect(page.getByRole('button', { name: 'New model', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'AI assistant' })).toHaveCount(0);
    await page.getByRole('link', { name: model.name, exact: true }).click();
    await expect(page.getByRole('heading', { name: model.name, exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Metrics', exact: true })).toBeVisible();
    await expect(
      page.getByRole('heading', { name: model.definition.metrics[0].label, exact: true }),
    ).toBeVisible();
    await expect(page.getByRole('button', { name: 'Save', exact: true })).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Usage and dependencies' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({ path: testInfo.outputPath('model-reader-mobile.png'), fullPage: true });
    await page
      .getByRole('textbox', { name: 'Search fields, metrics and segments' })
      .fill(model.definition.fields[0].name);
    await expect(page.getByText(model.definition.fields[0].label, { exact: true })).toBeVisible();

    await page.goto(`/browse?datasource=${connection.ulid}&table=orders`);
    await expect(page.getByRole('table', { name: /First \d+ rows/ })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Create model', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Generate dashboard', exact: true })).toHaveCount(
      0,
    );

    // A question of their own is only asked: there is nothing to save, no table and no SQL.
    await page.goto('/explore?new=1');
    await expect(page.getByText('Pick a model and ask your question.')).toBeVisible();
    await expect(page.getByRole('tab', { name: 'Tables' })).toHaveCount(0);
    await page.getByRole('button', { name: model.name }).first().click();
    await expect(page).toHaveURL(/\/explore\?/);
    await expect(page.getByRole('button', { name: 'Save analysis' })).toHaveCount(0);

    for (const path of [
      '/models/new?mode=sql',
      '/widgets/new?kind=sql',
      '/kits',
      '/primeiros-passos',
    ]) {
      await page.goto(path);
      await expect(page).toHaveURL(path.startsWith('/models') ? /\/models$/ : /\/home$/);
      await expect(page.getByRole('button', { name: 'AI assistant' })).toHaveCount(0);
    }
    expect(forbidden).toEqual([]);
  } finally {
    await request.delete(`/api/v1/organizations/members/${user.ulid}`, { headers: ownerHeaders });
  }
});
