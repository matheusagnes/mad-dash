import { execFileSync } from 'node:child_process';
import { writeFile } from 'node:fs/promises';
import AxeBuilder from '@axe-core/playwright';
import { expect, request as createRequest, test } from '@playwright/test';

test('missed routines show actionable diagnostics and recover after a new recorded run', async ({
  page,
  request,
}, testInfo) => {
  // Stamping past times is allowed only in this explicitly selected fictional instance.
  expect(process.env.PLAYWRIGHT_OVERDUE_FIXTURE_CONTAINER).toBe('mad-dash-operations-review');
  const api = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
  expect(api).toBe('http://127.0.0.1:18773');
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

    const stamp = (fresh: boolean) => {
      const script = `
        if (getenv('APP_ENV') !== 'testing' || getenv('DB_DATABASE') !== '/data/mad-dash-monitoring-app.sqlite') { throw new RuntimeException('Isolated testing database required'); }
        $db = new PDO('sqlite:/data/mad-dash-monitoring-app.sqlite');
        $db->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $fresh = $argv[3] === 'fresh';
        $at = time() - ($fresh ? 0 : 172800);
        $date = gmdate('Y-m-d H:i:s', $at);
        $db->beginTransaction();
        foreach ([['widget_alerts', 'last_evaluation', 'quiet', $argv[1]], ['dashboard_subscriptions', 'last_delivery', 'accepted', $argv[2]]] as [$table, $column, $status, $ulid]) {
          $state = json_encode(['status' => $status, 'finishedAt' => gmdate('c', $at)]);
          $sql = "UPDATE $table SET $column = ?, updated_at = ?, created_at = ?" . ($table === 'dashboard_subscriptions' ? ', last_sent_at = ?' : '') . " WHERE ulid = ? AND created_by IN (SELECT id FROM users WHERE email = 'monitor-owner@example.test') AND deleted_at IS NULL";
          $values = [$state, $date, gmdate('Y-m-d H:i:s', time() - 259200)];
          if ($table === 'dashboard_subscriptions') { $values[] = $date; }
          $values[] = $ulid;
          $q = $db->prepare($sql); $q->execute($values);
          if ($q->rowCount() !== 1) { throw new RuntimeException('Owned fixture task missing'); }
        }
        $db->commit();
        echo gmdate('c', $at);
      `;
      return execFileSync(
        'docker',
        [
          'exec',
          'mad-dash-operations-review',
          'php',
          '-r',
          script,
          alert.ulid,
          report.ulid,
          fresh ? 'fresh' : 'old',
        ],
        { encoding: 'utf8' },
      );
    };
    const previousAttempt = stamp(false);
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
    stamp(true);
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
