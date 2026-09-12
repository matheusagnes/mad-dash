import { readFile } from 'node:fs/promises';
import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a software house downloads a solution and maps it into another customer workspace', async ({
  page,
  request,
  browser,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const ownerHeaders = { Authorization: `Bearer ${await demoToken(request)}` };
  const sources = (
    await (await request.get('/api/v1/datasources', { headers: ownerHeaders })).json()
  ).data;
  const originalSource = sources.find((source: { engine: string }) => source.engine === 'sqlite');
  expect(originalSource).toBeTruthy();
  await page.goto('/settings/integrations');
  await page.getByText('Export a solution', { exact: true }).click();
  await page.getByLabel('Source dashboard', { exact: true }).selectOption({ label: 'Sales Demo' });
  const downloading = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Download package', exact: true }).click();
  const download = await downloading;
  const path = await download.path();
  expect(path).toBeTruthy();
  const buffer = await readFile(path!);
  const doc = JSON.parse(buffer.toString());
  expect(doc.format).toBe('mad-dash.solution');
  expect(doc.widgets.length).toBeGreaterThan(0);
  expect(buffer.toString()).not.toContain(originalSource.ulid);
  expect(buffer.toString()).not.toContain(originalSource.database);

  const registration = await request.post('/api/v1/auth/register', {
    data: {
      name: 'Customer review',
      email: `solution-${Date.now()}@example.test`,
      password: 'Solution-review-2026!',
      password_confirmation: 'Solution-review-2026!',
      organizationName: 'Customer workspace',
    },
  });
  expect(registration.status()).toBe(201);
  const { token } = (await registration.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  // A separate destination connection to the isolated E2E warehouse. No source
  // identifiers or credentials travel in the package itself.
  const connected = await request.post('/api/v1/datasources', {
    headers,
    data: {
      name: 'Customer warehouse',
      engine: 'sqlite',
      mode: 'direct',
      database: originalSource.database,
      readOnly: true,
    },
  });
  expect(connected.status()).toBe(201);
  const source = (await connected.json()).data;
  const context = await browser.newContext();
  const destination = await context.newPage();
  await useEnglishLocale(destination);
  await destination.addInitScript(
    (value: string) => window.sessionStorage.setItem('md.session.token', value),
    token,
  );
  const errors: string[] = [];
  destination.on('pageerror', (error) => errors.push(error.message));
  try {
    await destination.goto(`${new URL(page.url()).origin}/settings/integrations`);
    await destination
      .getByLabel('Package file (.json)')
      .setInputFiles({ name: 'sales.mad-dash.json', mimeType: 'application/json', buffer });
    const mapping = destination.getByLabel(`Destination for ${doc.sources[0].name} (sqlite)`);
    await expect(mapping).toBeVisible();
    await expect(
      destination
        .getByRole('region', { name: 'Solution packages', exact: true })
        .getByRole('button', { name: 'Review changes', exact: true }),
    ).toBeDisabled();
    await mapping.selectOption(source.ulid);
    await destination
      .getByRole('region', { name: 'Solution packages', exact: true })
      .getByRole('button', { name: 'Review changes', exact: true })
      .click();
    await expect(destination.getByRole('button', { name: 'Apply reviewed changes' })).toBeEnabled();
    await destination.setViewportSize({ width: 390, height: 844 });
    expect(
      await destination.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBe(true);
    await destination
      .getByRole('heading', { name: 'Proposed changes', exact: true })
      .scrollIntoViewIfNeeded();
    await destination.screenshot({
      path: testInfo.outputPath('solution-review-mobile.png'),
      fullPage: false,
    });
    await destination.getByRole('button', { name: 'Apply reviewed changes' }).click();
    await expect(destination.getByText('Solution installed', { exact: true })).toBeVisible();
    const imported = (await (await request.get('/api/v1/widgets', { headers })).json()).data;
    expect(imported.length).toBe(doc.widgets.length);
    for (const widget of imported) {
      const rendered = await request.get(`/api/v1/widgets/${widget.ulid}/render`, { headers });
      expect(rendered.ok()).toBe(true);
    }
    await destination.getByRole('link', { name: 'Sales Demo', exact: true }).click();
    await expect(destination).toHaveURL(/\/dashboards\/[^/]+\/edit$/);
    await expect(destination.getByRole('button', { name: 'Publish', exact: true })).toBeVisible();
    expect(errors).toEqual([]);
  } finally {
    await context.close();
  }
});
