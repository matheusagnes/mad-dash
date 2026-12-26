import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('delegated portfolio, restricted viewer and tab-local workspace switching', async ({
  page,
  browser,
  request,
}, testInfo) => {
  test.setTimeout(120_000);
  page.setDefaultTimeout(12_000);
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18771';
  const login = async (email: string) => {
    const response = await request.post(`${apiUrl}/api/v1/auth/login`, {
      data: { email, password: 'local-monitoring-demo' },
    });
    expect(response.ok()).toBe(true);
    return (await response.json()).data;
  };
  const owner = await login('monitor-owner@example.test');
  const viewer = await login('monitor-viewer@example.test');
  const ownerHeaders = { Authorization: `Bearer ${owner.token}` };
  const memberships = (
    await (await request.get(`${apiUrl}/api/v1/auth/me`, { headers: ownerHeaders })).json()
  ).data.organizations;
  const first = memberships.find(
    (organization: { name: string }) => organization.name === 'Loja Horizonte',
  );
  const second = memberships.find(
    (organization: { name: string }) => organization.name === 'Clínica Aurora',
  );
  expect(first).toBeTruthy();
  expect(second).toBeTruthy();
  for (const organization of [first, second]) {
    for (const user of [owner.user, viewer.user]) {
      const response = await request.put(
        `${apiUrl}/api/v1/organizations/members/${user.ulid}/operational-monitoring`,
        {
          headers: { ...ownerHeaders, 'X-Organization': organization.ulid },
          data: { enabled: false },
        },
      );
      expect(response.ok()).toBe(true);
    }
  }
  const authorize = async (target: Page, token: string) => {
    await target.addInitScript((value) => {
      if (!sessionStorage.getItem('md.session.token'))
        sessionStorage.setItem('md.session.token', value);
    }, token);
  };
  await authorize(page, owner.token);
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto('/operations');
  await expect(
    page.getByRole('heading', { name: 'Nenhum ambiente autorizado ainda' }),
  ).toBeVisible();
  await page.getByRole('link', { name: 'Gerenciar autorização no ambiente atual' }).click();
  await page
    .getByRole('switch', { name: 'Acompanhamento operacional para Equipe Parceira' })
    .click();
  await expect(
    page.getByRole('switch', { name: 'Acompanhamento operacional para Equipe Parceira' }),
  ).toBeChecked();
  await page
    .getByRole('switch', { name: 'Acompanhamento operacional para Suporte Parceiro' })
    .click();
  await expect(
    page.getByRole('switch', { name: 'Acompanhamento operacional para Suporte Parceiro' }),
  ).toBeChecked();
  await page.goto('/operations');
  await expect(page.getByRole('heading', { name: 'Loja Horizonte', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Clínica Aurora', exact: true })).toHaveCount(0);
  await expect(page.getByText('Precisa de atenção', { exact: true })).toBeVisible();

  // A second tab stays in the account's original workspace while this tab switches.
  const otherTab = await page.context().newPage();
  await authorize(otherTab, owner.token);
  await otherTab.goto(new URL('/operations', page.url()).href);
  await page
    .getByRole('button', { name: 'Ambiente atual: Loja Horizonte. Trocar ambiente' })
    .click();
  await page.getByRole('menuitem', { name: 'Clínica Aurora', exact: true }).click();
  // A closing menu fades out; axe would measure its contrast mid-animation.
  await expect(page.locator('[role="menu"]')).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: 'Ambiente atual: Clínica Aurora. Trocar ambiente' }),
  ).toBeVisible();
  await page.goto('/settings/team');
  await page
    .getByRole('switch', { name: 'Acompanhamento operacional para Equipe Parceira' })
    .click();
  await expect(
    page.getByRole('switch', { name: 'Acompanhamento operacional para Equipe Parceira' }),
  ).toBeChecked();
  await page.goto('/operations');
  await expect(page.getByRole('heading', { name: 'Clínica Aurora', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Loja Horizonte', exact: true })).toBeVisible();
  await otherTab.reload();
  await expect(
    otherTab.getByRole('button', { name: 'Ambiente atual: Loja Horizonte. Trocar ambiente' }),
  ).toBeVisible();
  // No alerts/reports/materializations are configured in these sample organizations.
  // Portuguese plural rules classify zero as "one" unless the zero form is supplied.
  await expect(page.getByText('0 configurados · 0 sem verificação', { exact: true })).toHaveCount(
    6,
  );
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({ path: testInfo.outputPath('monitoring-desktop.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({ path: testInfo.outputPath('monitoring-mobile.png'), fullPage: true });
  await page.setViewportSize({ width: 1440, height: 1000 });
  const firstCard = page
    .getByRole('article')
    .filter({ has: page.getByRole('heading', { name: 'Loja Horizonte', exact: true }) });
  const scoped = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname ===
        '/api/v1/organizations/current/operational-diagnostics' &&
      response.request().method() === 'GET',
  );
  await firstCard.getByRole('button', { name: 'Abrir Conexões', exact: true }).click();
  const sourceResponse = await scoped;
  expect(sourceResponse.request().headers()['x-organization']).toBe(first.ulid);
  expect(sourceResponse.ok()).toBe(true);
  await expect(page).toHaveURL(/\/operations\/details\?category=connections&state=attention$/);
  await expect(page.getByRole('article')).toHaveCount(1);
  await expect(page.getByText(/O último teste falhou/)).toBeVisible();
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({ path: testInfo.outputPath('diagnostics-desktop.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({ path: testInfo.outputPath('diagnostics-mobile.png'), fullPage: true });
  await page.getByRole('link', { name: 'Abrir recurso', exact: true }).click();
  await expect(page).toHaveURL(/\/connections\/[^/]+$/);
  await page.setViewportSize({ width: 1440, height: 1000 });

  const viewerContext = await browser.newContext({
    locale: 'pt-BR',
    viewport: { width: 1440, height: 1000 },
  });
  const partner = await viewerContext.newPage();
  partner.setDefaultTimeout(12_000);
  try {
    await authorize(partner, viewer.token);
    await partner.goto(new URL('/operations', page.url()).href);
    await expect(
      partner.getByRole('heading', { name: 'Loja Horizonte', exact: true }),
    ).toBeVisible();
    await expect(partner.getByRole('heading', { name: 'Clínica Aurora', exact: true })).toHaveCount(
      0,
    );
    await expect(
      partner.getByRole('link', { name: 'Gerenciar autorização no ambiente atual' }),
    ).toHaveCount(0);
    const restricted = partner.waitForResponse(
      (response) =>
        new URL(response.url()).pathname ===
          '/api/v1/organizations/current/operational-diagnostics' &&
        response.request().method() === 'GET',
    );
    await partner.getByRole('button', { name: 'Abrir Conexões', exact: true }).click();
    expect((await (await restricted).json()).data).toEqual([]);
    await expect(
      partner.getByRole('heading', { name: 'Nenhum recurso visível neste filtro' }),
    ).toBeVisible();
    await expect(partner.getByRole('link', { name: 'Abrir recurso', exact: true })).toHaveCount(0);
    await partner.goto(new URL('/operations', page.url()).href);
    await page.goto('/settings/team');
    await page
      .getByRole('switch', { name: 'Acompanhamento operacional para Suporte Parceiro' })
      .click();
    await expect(
      page.getByRole('switch', { name: 'Acompanhamento operacional para Suporte Parceiro' }),
    ).not.toBeChecked();
    await partner.getByRole('button', { name: 'Atualizar', exact: true }).click();
    await expect(
      partner.getByRole('heading', { name: 'Nenhum ambiente autorizado ainda' }),
    ).toBeVisible();
  } finally {
    await viewerContext.close();
    await otherTab.close();
  }
});

test('diagnostics opens authorized alert and report review without triggering delivery', async ({
  page,
  request,
}) => {
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18771';
  const login = await request.post(`${apiUrl}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  expect(login.ok()).toBe(true);
  const owner = (await login.json()).data;
  const headers = { Authorization: `Bearer ${owner.token}` };
  const widgetsResponse = await request.get(`${apiUrl}/api/v1/widgets`, { headers });
  expect(widgetsResponse.ok()).toBe(true);
  const widget = (await widgetsResponse.json()).data[0];
  const dashboardsResponse = await request.get(`${apiUrl}/api/v1/dashboards`, { headers });
  expect(dashboardsResponse.ok()).toBe(true);
  const dashboard = (await dashboardsResponse.json()).data[0];
  const cleanup: string[] = [];
  await page.addInitScript(
    (token) => sessionStorage.setItem('md.session.token', token),
    owner.token,
  );
  try {
    const alertResponse = await request.post(`${apiUrl}/api/v1/widgets/${widget.ulid}/alerts`, {
      headers,
      data: {
        metricPath: 'Revenue',
        aggregation: 'first',
        operator: 'gt',
        threshold: 100,
        recipients: ['diagnostic-fixture@example.test'],
        enabled: true,
      },
    });
    expect(alertResponse.ok()).toBe(true);
    const alert = (await alertResponse.json()).data;
    cleanup.push(`${apiUrl}/api/v1/widgets/${widget.ulid}/alerts/${alert.ulid}`);
    await page.goto('/operations/details?category=alerts&state=unverified');
    const alertCard = page
      .getByRole('article')
      .filter({ has: page.getByRole('heading', { name: widget.name, exact: true }) });
    await expect(alertCard).toBeVisible();
    await expect(alertCard.getByText(/Não há resultado válido visível/)).toBeVisible();
    await alertCard.getByRole('button', { name: 'Revisar alertas', exact: true }).click();
    await expect(page.getByRole('dialog', { name: 'Alertas de limite' })).toBeVisible();
    await page.keyboard.press('Escape');
    const reportResponse = await request.post(
      `${apiUrl}/api/v1/dashboards/${dashboard.ulid}/subscriptions`,
      {
        headers,
        data: {
          scheduleKind: 'daily',
          hour: 8,
          timezone: 'UTC',
          recipients: ['diagnostic-fixture@example.test'],
          enabled: true,
        },
      },
    );
    expect(reportResponse.ok()).toBe(true);
    const report = (await reportResponse.json()).data;
    cleanup.push(`${apiUrl}/api/v1/dashboards/${dashboard.ulid}/subscriptions/${report.ulid}`);
    await page.getByRole('combobox', { name: 'Categoria', exact: true }).selectOption('reports');
    const reportCard = page
      .getByRole('article')
      .filter({ has: page.getByRole('heading', { name: dashboard.name, exact: true }) });
    await expect(reportCard).toBeVisible();
    await reportCard.getByRole('button', { name: 'Revisar relatórios', exact: true }).click();
    await expect(page.getByRole('dialog', { name: 'Assinaturas', exact: true })).toBeVisible();
    await page.keyboard.press('Escape');
    const unchangedAlerts = (
      await (
        await request.get(`${apiUrl}/api/v1/widgets/${widget.ulid}/alerts`, { headers })
      ).json()
    ).data;
    expect(
      unchangedAlerts.find((value: { ulid: string }) => value.ulid === alert.ulid).evaluation,
    ).toBeNull();
    const unchangedReports = (
      await (
        await request.get(`${apiUrl}/api/v1/dashboards/${dashboard.ulid}/subscriptions`, {
          headers,
        })
      ).json()
    ).data;
    expect(
      unchangedReports.find((value: { ulid: string }) => value.ulid === report.ulid).delivery,
    ).toBeNull();
  } finally {
    for (const url of cleanup) expect((await request.delete(url, { headers })).ok()).toBe(true);
  }
});
