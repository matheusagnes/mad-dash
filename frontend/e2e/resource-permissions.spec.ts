import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test.use({ actionTimeout: 5000 });

test('group permission levels control reading, editing and delegated access management', async ({
  page,
  request,
  browser,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const email = `permission-editor-${Date.now()}@example.test`;
  const registered = await request.post('/api/v1/auth/register', {
    data: {
      name: 'Permission editor',
      email,
      password: 'Permission-editor-2026!',
      password_confirmation: 'Permission-editor-2026!',
      organizationName: 'Editor account',
    },
  });
  expect(registered.status()).toBe(201);
  const { token, user } = (await registered.json()).data;
  const editorHeaders = { Authorization: `Bearer ${token}` };
  const organization = (
    await (await request.get('/api/v1/organizations/current', { headers })).json()
  ).data;
  expect(
    (
      await request.post('/api/v1/organizations/members', {
        headers,
        data: { email, role: 'editor' },
      })
    ).status(),
  ).toBe(201);
  expect(
    (
      await request.post('/api/v1/organizations/switch', {
        headers: editorHeaders,
        data: { organization: organization.ulid },
      })
    ).ok(),
  ).toBe(true);
  await request.post('/api/v1/onboarding/skip', { headers: editorHeaders });
  const folderName = `Permission finance ${Date.now()}`;
  const folder = (
    await (
      await request.post('/api/v1/collections', { headers, data: { name: folderName } })
    ).json()
  ).data;
  const groupName = `Finance operators ${Date.now()}`;
  const group = (
    await (
      await request.post('/api/v1/organizations/current/groups', {
        headers,
        data: { name: groupName, userIds: [user.ulid] },
      })
    ).json()
  ).data;
  const widgets = (await (await request.get('/api/v1/widgets', { headers })).json()).data;
  const sample = widgets.find((widget: { name: string }) => widget.name === 'Revenue by month');
  const source = (await (await request.get(`/api/v1/widgets/${sample.ulid}`, { headers })).json())
    .data;
  const created = await request.post('/api/v1/widgets', {
    headers,
    data: {
      name: `Permission analysis ${Date.now()}`,
      kind: 'sql',
      dataSourceUlid: source.dataSource.ulid,
      spec: source.spec,
    },
  });
  expect(created.status()).toBe(201);
  const widget = (await created.json()).data;
  expect(
    (
      await request.patch(`/api/v1/widgets/${widget.ulid}`, {
        headers,
        data: { collectionUlid: folder.ulid },
      })
    ).ok(),
  ).toBe(true);
  const accessUrl = `/api/v1/collections/${folder.ulid}/access`;
  expect(
    (
      await request.put(accessUrl, {
        headers,
        data: {
          restricted: true,
          userIds: [],
          groupIds: [group.ulid],
          groupPermissions: { [group.ulid]: 'edit' },
        },
      })
    ).ok(),
  ).toBe(true);
  const editorContext = await browser.newContext();
  const editor = await editorContext.newPage();
  await useEnglishLocale(editor);
  await editor.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
  const saveAccess = async () => {
    const saved = page.waitForResponse(
      (response) => response.url().endsWith(accessUrl) && response.request().method() === 'PUT',
    );
    await page.getByRole('button', { name: 'Save access', exact: true }).click();
    expect((await saved).ok()).toBe(true);
  };
  try {
    await page.goto('/widgets');
    await page.getByRole('button', { name: new RegExp(folderName) }).click();
    await page.getByRole('button', { name: `Edit collection ${folderName}`, exact: true }).click();
    const level = page.getByRole('combobox', { name: `Permission for ${groupName}`, exact: true });
    await expect(level).toHaveValue('edit');
    await level.selectOption('view');
    await page.setViewportSize({ width: 390, height: 844 });
    await level.scrollIntoViewIfNeeded();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({
      path: testInfo.outputPath('resource-permissions-mobile.png'),
      fullPage: true,
    });

    await saveAccess();

    await editor.goto(`/widgets/${widget.ulid}/edit`);
    await expect(editor).toHaveURL(new RegExp(`/widgets/${widget.ulid}$`));
    await expect(editor.getByRole('region', { name: 'Visualization' })).toBeVisible();
    await expect(editor.getByRole('link', { name: 'Edit analysis' })).toHaveCount(0);
    expect(
      (
        await request.patch(`/api/v1/widgets/${widget.ulid}`, {
          headers: editorHeaders,
          data: { collectionUlid: null },
        })
      ).status(),
    ).toBe(403);

    await level.selectOption('edit');
    await saveAccess();
    await editor.goto(`/widgets/${widget.ulid}/edit`);
    const inspector = editor.getByRole('complementary', { name: 'Configure analysis' });
    await expect(inspector).toBeVisible();
    await inspector.getByRole('tab', { name: 'Visual', exact: true }).click();
    await inspector.getByLabel('Title', { exact: true }).fill('Finance team reviewed');
    const saved = editor.waitForResponse(
      (response) =>
        response.url().endsWith(`/widgets/${widget.ulid}`) &&
        response.request().method() === 'PATCH',
    );
    await editor.getByRole('button', { name: 'Save', exact: true }).click();
    expect((await saved).ok()).toBe(true);
    expect(
      (
        await (
          await request.get(`/api/v1/widgets/${widget.ulid}`, { headers: editorHeaders })
        ).json()
      ).data.spec.display.style.title,
    ).toBe('Finance team reviewed');
    expect((await request.get(accessUrl, { headers: editorHeaders })).status()).toBe(403);

    await level.selectOption('manage');
    await saveAccess();
    await editor.goto('/widgets');
    await editor.getByRole('button', { name: new RegExp(folderName) }).click();
    await editor
      .getByRole('button', { name: `Edit collection ${folderName}`, exact: true })
      .click();
    await expect(
      editor.getByRole('combobox', { name: `Permission for ${groupName}`, exact: true }),
    ).toHaveValue('manage');
    await expect(editor.getByRole('link', { name: 'Manage groups', exact: true })).toHaveCount(0);
    expect((await request.get(accessUrl, { headers: editorHeaders })).status()).toBe(200);
  } finally {
    await editorContext.close();
    await request.delete(`/api/v1/widgets/${widget.ulid}`, { headers });
    await request.delete(`/api/v1/collections/${folder.ulid}`, { headers });
    await request.delete(`/api/v1/organizations/current/groups/${group.ulid}`, { headers });
    await request.delete(`/api/v1/organizations/members/${user.ulid}`, { headers });
  }
});
