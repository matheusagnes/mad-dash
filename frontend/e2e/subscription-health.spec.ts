import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

const workerEnv = process.env.PLAYWRIGHT_WORKER_ENV
  ? JSON.parse(readFileSync(process.env.PLAYWRIGHT_WORKER_ENV, 'utf8'))
  : {};
const backend = fileURLToPath(new URL('../../backend/', import.meta.url));

test('failed and paused scheduled destinations can be diagnosed and corrected from the subscription dialog', async ({
  page,
  request,
}, testInfo) => {
  test.setTimeout(60_000);
  page.setDefaultTimeout(10_000);
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const sources = (await (await request.get('/api/v1/datasources', { headers })).json()).data;
  const source = (Array.isArray(sources) ? sources : sources.items).find(
    (item: { engine: string }) => item.engine === 'sqlite',
  );
  let widget: string | undefined;
  let dashboard: string | undefined;
  let channel: string | undefined;
  let subscription: string | undefined;
  const runReport = () =>
    JSON.parse(
      execFileSync(
        process.env.PLAYWRIGHT_PHP || 'php',
        ['tests/Browser/send-subscription.php', subscription!],
        { cwd: backend, env: { ...process.env, ...workerEnv }, encoding: 'utf8', timeout: 15_000 },
      ),
    ).delivery;
  const open = async () => {
    await page.goto(`/dashboards/${dashboard}`);
    await page.getByRole('button', { name: 'More actions', exact: true }).first().click();
    await page.getByRole('menuitem', { name: 'Subscriptions', exact: true }).click();
    // A closing menu fades out; axe would measure its contrast mid-animation.
    await expect(page.locator('[role="menu"]')).toHaveCount(0);
    return page.getByRole('dialog', { name: 'Email subscriptions' });
  };
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  try {
    const created = await request.post('/api/v1/widgets', {
      headers,
      data: {
        name: 'Subscription health fixture',
        kind: 'sql',
        dataSourceUlid: source.ulid,
        spec: { sql: 'SELECT 12 AS orders', params: [], display: { type: 'table' } },
      },
    });
    expect(created.status()).toBe(201);
    widget = (await created.json()).data.ulid;
    const board = await request.post('/api/v1/dashboards', {
      headers,
      data: { name: 'Subscription health journey' },
    });
    expect(board.status()).toBe(201);
    dashboard = (await board.json()).data.ulid;
    expect(
      (
        await request.patch(`/api/v1/dashboards/${dashboard}`, {
          headers,
          data: { layout: { tabs: [], items: [{ widget, x: 0, y: 0, w: 12, h: 5 }] } },
        })
      ).ok(),
    ).toBe(true);
    expect((await request.post(`/api/v1/dashboards/${dashboard}/publish`, { headers })).ok()).toBe(
      true,
    );
    const target = await request.post('/api/v1/notification-channels', {
      headers,
      data: {
        name: 'Subscription test destination',
        type: 'webhook',
        config: { url: 'https://hooks.example.com/subscription-fixture' },
      },
    });
    expect(target.status()).toBe(201);
    channel = (await target.json()).data.ulid;
    const schedule = await request.post(`/api/v1/dashboards/${dashboard}/subscriptions`, {
      headers,
      data: {
        scheduleKind: 'daily',
        hour: 8,
        timezone: 'UTC',
        recipients: [],
        channels: [channel],
      },
    });
    expect(schedule.status()).toBe(201);
    subscription = (await schedule.json()).data.ulid;
    expect(runReport()).toMatchObject({
      status: 'failed',
      accepted: 0,
      failed: 1,
      renderedWidgets: 1,
    });
    let modal = await open();
    await expect(modal.getByText('Delivery attempt failed', { exact: true })).toBeVisible();
    await expect(modal.getByText(/Last completed attempt:/)).toBeVisible();
    await modal.getByText('View details', { exact: true }).click();
    await expect(modal.getByText('Targets: 0 accepted, 1 failed, 0 skipped.')).toBeVisible();
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
    await modal.screenshot({ path: testInfo.outputPath('subscription-failure-mobile.png') });

    expect(
      (
        await request.patch(`/api/v1/notification-channels/${channel}`, {
          headers,
          data: { enabled: false },
        })
      ).ok(),
    ).toBe(true);
    expect(runReport()).toMatchObject({
      status: 'skipped',
      reason: 'disabled_channels',
      accepted: 0,
      skipped: 1,
    });
    modal = await open();
    await expect(modal.getByText('Sending skipped', { exact: true })).toBeVisible();
    await modal.getByRole('button', { name: /Edit subscription/ }).click();
    const paused = modal.getByRole('checkbox', { name: /Subscription test destination.*Disabled/ });
    await expect(paused).toBeChecked();
    await paused.click();
    await expect(paused).toHaveCount(0);
    await modal.getByLabel('Recipients', { exact: true }).fill('ops@example.com');
    await modal.getByLabel('Recipients', { exact: true }).press('Enter');
    await modal.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(
      modal.getByText('No delivery attempt is available for this configuration.'),
    ).toBeVisible();
    expect(runReport()).toMatchObject({
      status: 'accepted',
      accepted: 1,
      failed: 0,
      renderedWidgets: 1,
    });
    modal = await open();
    await expect(
      modal.getByText('Sending accepted by destinations', { exact: true }),
    ).toBeVisible();
    await modal.getByText('View details', { exact: true }).click();
    await expect(modal.getByText(/does not confirm inbox delivery/)).toBeVisible();
    await expect(modal.getByText('Dashboard version: 1.')).toBeVisible();
    await modal.screenshot({ path: testInfo.outputPath('subscription-accepted-mobile.png') });
    await modal.getByRole('switch', { name: /Enable subscription/ }).click();
    await expect(modal.getByText(/Schedule paused/)).toBeVisible();
    await expect(modal.getByText(/Next scheduled time:/)).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    if (dashboard) await request.delete(`/api/v1/dashboards/${dashboard}`, { headers });
    if (widget) await request.delete(`/api/v1/widgets/${widget}`, { headers });
    if (channel) await request.delete(`/api/v1/notification-channels/${channel}`, { headers });
  }
});
