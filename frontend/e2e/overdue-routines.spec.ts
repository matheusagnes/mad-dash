import { writeFile } from 'node:fs/promises';
import AxeBuilder from '@axe-core/playwright';
import { expect, request as createRequest, test } from '@playwright/test';
import { tell } from './instance';

test('missed routines show actionable diagnostics and recover after a new recorded run', async ({
  page,
  request,
}, testInfo) => {
  const api = process.env.PLAYWRIGHT_API_URL;
  const login = await request.post(`${api}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  expect(login.ok()).toBe(true);
  const owner = (await login.json()).data;
  const headers = { Authorization: `Bearer ${owner.token}` };
  const cleanupUrls: string[] = [];
  try {
    const widget = (await (await request.get(`${api}/api/v1/widgets`, { headers })).json()).data[0];
    const dashboard = (await (await request.get(`${api}/api/v1/dashboards`, { headers })).json())
      .data[0];
    const alertResponse = await request.post(`${api}/api/v1/widgets/${widget.ulid}/alerts`, {
      headers,
      data: {
        metricPath: 'Revenue',
        aggregation: 'first',
        operator: 'gt',
        threshold: 100,
        recipients: ['overdue-fixture@example.test'],
        enabled: true,
      },
    });
    expect(alertResponse.ok()).toBe(true);
    const alert = (await alertResponse.json()).data;
    cleanupUrls.push(`${api}/api/v1/widgets/${widget.ulid}/alerts/${alert.ulid}`);
    const reportResponse = await request.post(
      `${api}/api/v1/dashboards/${dashboard.ulid}/subscriptions`,
      {
        headers,
        data: {
          scheduleKind: 'daily',
          hour: (new Date().getUTCHours() + 22) % 24,
          timezone: 'UTC',
          recipients: ['overdue-fixture@example.test'],
          enabled: true,
        },
      },
    );
    expect(reportResponse.ok()).toBe(true);
    const report = (await reportResponse.json()).data;
    cleanupUrls.push(`${api}/api/v1/dashboards/${dashboard.ulid}/subscriptions/${report.ulid}`);

    // Nobody can wait two days, so their last attempt was that long ago.
    const previousAttempt = tell('attempted', '48h', alert.ulid, report.ulid);
    await page.addInitScript((token) => {
      sessionStorage.setItem('md.session.token', token);
      localStorage.setItem(
        'md.ui',
        JSON.stringify({ state: { locale: 'pt-BR', theme: 'light' }, version: 0 }),
      );
    }, owner.token);
    for (const [category, ulid, explanation] of [
      ['alerts', alert.ulid, 'A avaliação está atrasada em mais de 30 minutos'],
      ['reports', report.ulid, 'Passaram mais de 30 minutos do horário previsto'],
    ]) {
      await page.setViewportSize({ width: 390, height: 844 });
      await page.goto(`/operations/details?category=${category}&state=attention`);
      const row = page.getByRole('article').filter({ hasText: ulid.slice(-8) });
      await expect(row).toBeVisible();
      await expect(row).toContainText(explanation);
      await expect(row).toContainText('Precisa de atenção');
      expect(
        await page.getByRole('main').evaluate((main) => main.scrollWidth <= main.clientWidth),
      ).toBe(true);
      const scan = await new AxeBuilder({ page }).analyze();
      const auditPath = testInfo.outputPath(`${category}-axe.json`);
      await writeFile(
        auditPath,
        JSON.stringify({ violations: scan.violations, incomplete: scan.incomplete }, null, 2),
      );
      await testInfo.attach(`${category}-axe`, {
        path: auditPath,
        contentType: 'application/json',
      });
      expect(scan.violations).toEqual([]);
      await page.screenshot({ path: testInfo.outputPath(`${category}-overdue.png`) });
    }
    // Reading diagnostics did not replace the simulated attempt with a real one.
    const alerts = (
      await (await request.get(`${api}/api/v1/widgets/${widget.ulid}/alerts`, { headers })).json()
    ).data;
    expect(
      alerts.find((value: { ulid: string }) => value.ulid === alert.ulid).evaluation,
    ).toMatchObject({ status: 'quiet', finishedAt: previousAttempt });
    const reports = (
      await (
        await request.get(`${api}/api/v1/dashboards/${dashboard.ulid}/subscriptions`, { headers })
      ).json()
    ).data;
    expect(
      reports.find((value: { ulid: string }) => value.ulid === report.ulid).delivery,
    ).toMatchObject({ status: 'accepted', finishedAt: previousAttempt });
    tell('attempted', '0s', alert.ulid, report.ulid);
    for (const [category, ulid] of [
      ['reports', report.ulid],
      ['alerts', alert.ulid],
    ]) {
      await page.goto(`/operations/details?category=${category}&state=attention`);
      await expect(page.getByRole('status')).toBeVisible();
      await expect(page.getByRole('article').filter({ hasText: ulid.slice(-8) })).toHaveCount(0);
      const response = await request.get(
        `${api}/api/v1/organizations/current/operational-diagnostics?category=${category}&state=recorded_ok`,
        { headers },
      );
      expect(response.ok()).toBe(true);
      expect(
        (await response.json()).data.some((value: { ulid: string }) => value.ulid === ulid),
      ).toBe(true);
    }
  } finally {
    const cleanup = await createRequest.newContext();
    try {
      for (const url of cleanupUrls)
        expect((await cleanup.delete(url, { headers, timeout: 5000 })).ok()).toBe(true);
      expect(
        (await cleanup.post(`${api}/api/v1/auth/logout`, { headers, timeout: 5000 })).ok(),
      ).toBe(true);
    } finally {
      await cleanup.dispose();
    }
  }
});
