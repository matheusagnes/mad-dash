import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('a group keeps a reader from downloading, a link its visitors, and the trail has it all', async ({
  page,
  browser,
  request,
}, testInfo) => {
  test.setTimeout(120_000);
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const stamp = Date.now();
  const email = `no-files-${stamp}@example.test`;
  const name = `Reader ${stamp}`;
  const password = 'No-files-reader-2026!';
  const registered = await request.post('/api/v1/auth/register', {
    data: {
      name,
      email,
      password,
      password_confirmation: password,
      organizationName: 'Reader account',
    },
  });
  expect(registered.status()).toBe(201);
  const { token } = (await registered.json()).data;
  const organization = (
    await (await request.get('/api/v1/organizations/current', { headers })).json()
  ).data;
  const reader = { Authorization: `Bearer ${token}`, 'X-Organization': organization.ulid };
  await request.post('/api/v1/organizations/members', { headers, data: { email, role: 'viewer' } });
  const boards = (await (await request.get('/api/v1/dashboards', { headers })).json()).data;
  const board = boards.find((one: { name: string }) => one.name === 'Sales Demo');
  const members = (await (await request.get('/api/v1/organizations/members', { headers })).json())
    .data;
  const ulid = members.find((one: { email: string }) => one.email === email).ulid;
  const visitors = await browser.newContext({ locale: 'en-US' });
  const readers = await browser.newContext();
  let group: string | undefined;
  try {
    // The group, on the screen.
    await page.goto('/settings/groups');
    await page.getByRole('button', { name: 'Create group', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Create group', exact: true });
    await dialog.getByLabel('Group name', { exact: true }).fill(`No files ${stamp}`);
    await dialog.getByRole('textbox', { name: 'Search participants by name or email' }).fill(email);
    await dialog.getByRole('checkbox', { name: new RegExp(email) }).check();
    await dialog.getByRole('switch', { name: 'May download results' }).click();
    await dialog.getByRole('button', { name: 'Save group', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    const groups = (
      await (await request.get('/api/v1/organizations/current/groups', { headers })).json()
    ).data;
    group = groups.find((one: { name: string }) => one.name === `No files ${stamp}`).ulid;

    // The reader sees the numbers, has no button, and gets nothing by hand either.
    const reading = await readers.newPage();
    await useEnglishLocale(reading);
    await reading.addInitScript(
      ([session, home]) => {
        window.sessionStorage.setItem('md.session.token', session);
        window.sessionStorage.setItem('md.session.organization', home);
      },
      [token, organization.ulid],
    );
    await reading.goto(`/dashboards/${board.ulid}`);
    await expect(reading.getByText('Revenue by month')).toBeVisible({ timeout: 20_000 });
    await reading.getByRole('button', { name: 'More actions' }).first().click();
    await expect(reading.getByRole('menuitem', { name: 'Versions' })).toBeVisible();
    await expect(reading.getByRole('menuitem', { name: /Excel|XLSX|PDF/ })).toHaveCount(0);
    for (const [path, data] of [
      ['/api/v1/downloads', { format: 'csv', dashboard: board.ulid }],
      [`/api/v1/dashboards/${board.ulid}/exports`, { locale: 'en' }],
    ] as const) {
      const byHand = await request.post(path, { headers: reader, data });
      expect(byHand.status()).toBe(403);
      expect((await byHand.json()).error.code).toBe('download.forbidden');
    }

    // A public link, first with downloads and then without, at the same address.
    const link = `/api/v1/dashboards/${board.ulid}/public-link`;
    const made = (await (await request.post(link, { headers, data: { downloads: true } })).json())
      .data;
    const visit = await visitors.newPage();
    await visit.goto(`/p/${made.token}`);
    await expect(visit.getByText('Revenue by month')).toBeVisible({ timeout: 20_000 });
    await expect(visit.getByRole('button', { name: /PDF/ })).toBeVisible();
    const channel = `/api/public/v1/dashboards/${made.token}`;
    expect((await request.post(`${channel}/downloads`, { data: { format: 'csv' } })).status()).toBe(
      204,
    );

    await request.post(link, { headers, data: { downloads: false } });
    await visit.reload();
    await expect(visit.getByText('Revenue by month')).toBeVisible({ timeout: 20_000 });
    await expect(visit.getByRole('button', { name: /PDF/ })).toHaveCount(0);
    for (const path of ['downloads', 'exports']) {
      const refused = await request.post(`${channel}/${path}`, { data: { format: 'csv' } });
      expect(refused.status()).toBe(403);
    }

    // The trail.
    await page.goto('/settings/audit');
    const lines = page.getByRole('list', { name: 'Audit trail' }).getByRole('listitem');
    await page.getByLabel('Action').selectOption('downloaded');
    await expect(lines.first()).toContainText('Visitor');
    await expect(lines.first()).toContainText('dashboard Sales Demo');
    await expect(lines.first()).toContainText('format: csv');
    await page.getByLabel('Action').selectOption('');
    await page.getByRole('combobox', { name: 'Person', exact: true }).selectOption(ulid);
    await expect(lines.filter({ hasText: 'Saw: dashboard Sales Demo' })).toHaveCount(1);
    await page.getByRole('button', { name: 'Clear filters' }).waitFor({ state: 'detached' });
    const saved = page.waitForEvent('download');
    await page.getByRole('button', { name: 'Download CSV' }).click();
    expect((await saved).suggestedFilename()).toMatch(/^audit-.*\.csv$/);
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 844 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
      await page.screenshot({ path: testInfo.outputPath(`audit-${width}.png`), fullPage: true });
    }

    // A reader has neither the screen nor the lines.
    expect(
      (await request.get('/api/v1/organizations/current/audit', { headers: reader })).status(),
    ).toBe(403);
    await reading.goto('/settings/audit');
    await expect(reading.getByRole('list', { name: 'Audit trail' })).toHaveCount(0);
  } finally {
    await request.delete(`/api/v1/dashboards/${board.ulid}/public-link`, { headers });
    if (group) await request.delete(`/api/v1/organizations/current/groups/${group}`, { headers });
    await request.delete(`/api/v1/organizations/members/${ulid}`, { headers });
    await visitors.close();
    await readers.close();
  }
});
