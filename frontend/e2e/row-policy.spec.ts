import { expect, test } from '@playwright/test';
import { demoToken, useEnglishLocale } from './helpers';

test('admin prepares and reviews a real row policy on mobile without activating it', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  const demoHeaders = { Authorization: `Bearer ${await demoToken(request)}` };
  const sources = (
    await (await request.get('/api/v1/datasources', { headers: demoHeaders })).json()
  ).data;
  const demo = (await (await request.get('/api/v1/auth/me', { headers: demoHeaders })).json()).data
    .user;
  // A separate organization keeps review baselines independent of other specs'
  // legitimate membership and group changes in the shared demonstration space.
  const registration = await request.post('/api/v1/auth/register', {
    data: {
      name: 'Row policy administrator',
      email: `row-policy-${Date.now()}@example.test`,
      password: 'Row-policy-2026!',
      password_confirmation: 'Row-policy-2026!',
      organizationName: 'Row policy review',
    },
  });
  expect(registration.status()).toBe(201);
  const { token } = (await registration.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  await page.addInitScript(
    (value: string) => window.sessionStorage.setItem('md.session.token', value),
    token,
  );
  await request.post('/api/v1/onboarding/skip', { headers });
  expect(
    (
      await request.post('/api/v1/organizations/members', {
        headers,
        data: { email: demo.email, role: 'viewer' },
      })
    ).status(),
  ).toBe(201);
  const original =
    sources.find(
      (source: { engine: string; name: string }) =>
        source.engine === 'sqlite' && /demo/i.test(source.name),
    ) ?? sources.find((source: { engine: string }) => source.engine === 'sqlite');
  const response = await request.post('/api/v1/datasources', {
    headers,
    data: {
      name: `Row rules ${Date.now()}`,
      engine: 'sqlite',
      mode: 'direct',
      database: original.database,
      readOnly: true,
    },
  });
  expect(response.status()).toBe(201);
  const source = (await response.json()).data;
  const path = `/api/v1/datasources/${source.ulid}/row-policy`;
  try {
    const documentResponse = await request.get(path, { headers });
    expect(documentResponse.status()).toBe(200);
    const document = (await documentResponse.json()).data;
    const table = document.tables.find(
      (entry: {
        name: string;
        type: string;
        eligible: boolean;
        columns: { name: string; inputKind: string }[];
      }) =>
        entry.type === 'table' &&
        entry.eligible &&
        entry.columns.some((column) => column.name === 'id' && column.inputKind === 'text'),
    );
    expect(table).toBeTruthy();
    const member = document.members.find((entry: { ulid: string }) => entry.ulid === demo.ulid);
    await page.goto('/settings/data-access');
    await page
      .getByRole('textbox', { name: 'Search connection, table, model or dashboard' })
      .fill(source.name);
    await page.getByRole('button', { name: 'Configure rules', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Data access rules', exact: true });
    await expect(dialog.getByText('Prepared rules · protection disabled')).toBeVisible();
    await dialog.getByRole('combobox', { name: 'Add table', exact: true }).selectOption(table.name);
    await dialog.getByRole('button', { name: 'Add', exact: true }).click();
    await dialog.getByRole('combobox', { name: 'Access column', exact: true }).selectOption('id');
    await dialog.getByRole('button', { name: 'Add person or group', exact: true }).click();
    await dialog
      .getByRole('combobox', { name: 'Person or group', exact: true })
      .selectOption(`user:${member.ulid}`);
    await dialog
      .getByRole('textbox', { name: 'Allowed values', exact: true })
      .fill('1\n9007199254740993');
    await page.screenshot({
      path: testInfo.outputPath('row-policy-desktop.png'),
      animations: 'disabled',
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(dialog).toBeVisible();
    expect(await dialog.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(
      true,
    );
    await page.screenshot({
      path: testInfo.outputPath('row-policy-mobile.png'),
      animations: 'disabled',
    });
    await dialog.getByRole('button', { name: 'Review rules', exact: true }).click();
    await expect(
      dialog.getByRole('heading', { name: 'Review who can access the data' }),
    ).toBeVisible();
    await expect(dialog.getByText('"1", "9007199254740993"', { exact: true })).toBeVisible();
    const beforeSave = (await (await request.get(path, { headers })).json()).data;
    expect(beforeSave.rules).toEqual([]);
    await dialog
      .getByRole('combobox', { name: 'Person to test', exact: true })
      .selectOption(member.ulid);
    await dialog.getByRole('button', { name: 'Test access', exact: true }).click();
    await expect(
      dialog.getByText('Applied this person’s direct and group permissions.'),
    ).toBeVisible();
    const sample = dialog.getByRole('table', { name: 'Sample of allowed data' });
    await expect(sample.locator('tbody tr')).toHaveCount(1);
    await expect(sample.locator('tbody tr').first().getByRole('cell').first()).toHaveText('1');
    await expect(dialog.getByRole('button', { name: 'Test access', exact: true })).toBeFocused();
    await sample.scrollIntoViewIfNeeded();
    expect(await dialog.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(
      true,
    );
    await page.screenshot({
      path: testInfo.outputPath('row-policy-review-mobile.png'),
      animations: 'disabled',
    });
    await dialog.getByRole('button', { name: 'Save reviewed rules', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    const saved = (await (await request.get(path, { headers })).json()).data;
    expect(saved.enabled).toBe(false);
    expect(saved.connectionReviewed).toBe(false);
    expect(saved.rules[0].grants[0].values.sort()).toEqual(['1', '9007199254740993']);
    await page.getByRole('button', { name: 'Configure rules', exact: true }).click();
    await expect(dialog.getByRole('textbox', { name: 'Allowed values', exact: true })).toHaveValue(
      saved.rules[0].grants[0].values.join('\n'),
    );
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  } finally {
    await request.delete(`/api/v1/datasources/${source.ulid}`, { headers });
    await request.delete(`/api/v1/organizations/members/${demo.ulid}`, { headers });
  }
});
