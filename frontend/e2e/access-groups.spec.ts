import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('an administrator grants and revokes real connection access through a group', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const email = `group-reader-${Date.now()}@example.test`;
  const registered = await request.post('/api/v1/auth/register', {
    data: {
      name: 'Group reader',
      email,
      password: 'Group-reader-2026!',
      password_confirmation: 'Group-reader-2026!',
      organizationName: 'Reader account',
    },
  });
  expect(registered.status()).toBe(201);
  const { token, user } = (await registered.json()).data;
  const readerHeaders = { Authorization: `Bearer ${token}` };
  const organization = (
    await (await request.get('/api/v1/organizations/current', { headers })).json()
  ).data;
  expect(
    (
      await request.post('/api/v1/organizations/members', {
        headers,
        data: { email, role: 'viewer' },
      })
    ).status(),
  ).toBe(201);
  expect(
    (
      await request.post('/api/v1/organizations/switch', {
        headers: readerHeaders,
        data: { organization: organization.ulid },
      })
    ).ok(),
  ).toBe(true);
  const sources = (await (await request.get('/api/v1/datasources', { headers })).json()).data;
  const original = sources.find((source: { engine: string }) => source.engine === 'sqlite');
  const created = await request.post('/api/v1/datasources', {
    headers,
    data: {
      name: `Group finance ${Date.now()}`,
      engine: 'sqlite',
      mode: 'direct',
      database: original.database,
      readOnly: true,
    },
  });
  expect(created.status()).toBe(201);
  const source = (await created.json()).data;
  const groupName = `Finance team ${Date.now()}`;
  let groupId: string | undefined;
  try {
    await page.goto('/settings/groups');
    await page.getByRole('button', { name: 'Create group', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Create group', exact: true });
    await dialog.getByLabel('Group name', { exact: true }).fill(groupName);
    await dialog.getByRole('textbox', { name: 'Search participants by name or email' }).fill(email);
    await dialog.getByRole('checkbox', { name: new RegExp(email) }).check();
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({ path: testInfo.outputPath('access-group-mobile.png'), fullPage: true });
    await dialog.getByRole('button', { name: 'Save group', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    const groups = (
      await (await request.get('/api/v1/organizations/current/groups', { headers })).json()
    ).data;
    groupId = groups.find((group: { name: string }) => group.name === groupName).ulid;
    await page.goto(`/connections/${source.ulid}`);
    const access = page.getByRole('region', { name: 'Access', exact: true });
    await access.getByRole('switch').check();
    await access.getByRole('button', { name: 'Save access' }).click();
    await expect(access.getByRole('button', { name: 'Save access' })).toBeDisabled();
    expect(
      (
        await request.get(`/api/v1/datasources/${source.ulid}`, { headers: readerHeaders })
      ).status(),
    ).toBe(404);
    await access.getByRole('checkbox', { name: new RegExp(groupName) }).check();
    await access.getByRole('button', { name: 'Save access' }).click();
    await expect(access.getByRole('button', { name: 'Save access' })).toBeDisabled();
    expect(
      (
        await request.get(`/api/v1/datasources/${source.ulid}`, { headers: readerHeaders })
      ).status(),
    ).toBe(200);
    await page.goto('/settings/groups');
    await page.getByRole('button', { name: `Edit group ${groupName}`, exact: true }).click();
    const edit = page.getByRole('dialog', { name: 'Edit group', exact: true });
    await edit.getByRole('textbox', { name: 'Search participants by name or email' }).fill(email);
    await edit.getByRole('checkbox', { name: new RegExp(email) }).uncheck();
    await edit.getByRole('button', { name: 'Save group', exact: true }).click();
    await expect(edit).toHaveCount(0);
    expect(
      (
        await request.get(`/api/v1/datasources/${source.ulid}`, { headers: readerHeaders })
      ).status(),
    ).toBe(404);
    expect((await request.get(`/api/v1/datasources/${source.ulid}`, { headers })).status()).toBe(
      200,
    );
  } finally {
    if (groupId)
      await request.delete(`/api/v1/organizations/current/groups/${groupId}`, { headers });
    await request.delete(`/api/v1/datasources/${source.ulid}`, { headers });
    await request.delete(`/api/v1/organizations/members/${user.ulid}`, { headers });
  }
});
