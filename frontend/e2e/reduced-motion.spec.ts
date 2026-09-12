import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('embed and public loading indicators honor a live reduced-motion change', async ({
  page,
  request,
}, testInfo) => {
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
  const login = await request.post(`${apiUrl}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  expect(login.ok()).toBe(true);
  const { token } = (await login.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  const dashboards = (await (await request.get(`${apiUrl}/api/v1/dashboards`, { headers })).json())
    .data;
  const source = (
    await (
      await request.get(`${apiUrl}/api/v1/dashboards/${dashboards[0].ulid}`, { headers })
    ).json()
  ).data;
  const created = await request.post(`${apiUrl}/api/v1/dashboards`, {
    headers,
    data: { name: 'Revisão local de movimento' },
  });
  expect(created.status()).toBe(201);
  const dashboard = (await created.json()).data.ulid;
  let release = () => {};
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  try {
    expect(
      (
        await request.patch(`${apiUrl}/api/v1/dashboards/${dashboard}`, {
          headers,
          data: { layout: source.layout, filters: source.filters },
        })
      ).ok(),
    ).toBe(true);
    expect(
      (
        await request.post(`${apiUrl}/api/v1/dashboards/${dashboard}/publish`, {
          headers,
          data: {},
        })
      ).ok(),
    ).toBe(true);
    for (const channel of ['embed', 'public'] as const) {
      await page.emulateMedia({ reducedMotion: 'no-preference' });
      const minted = await request.post(
        `${apiUrl}/api/v1/dashboards/${dashboard}/${channel === 'embed' ? 'embed-token' : 'public-link'}`,
        { headers, data: channel === 'embed' ? { ttl: 300 } : {} },
      );
      expect(minted.ok()).toBe(true);
      const readerToken = (await minted.json()).data.token;
      if (channel === 'embed') {
        await page.goto(
          `/embed-demo.html?dash=${dashboard}&token=${encodeURIComponent(readerToken)}`,
        );
        await page.getByRole('button', { name: 'Mount', exact: true }).click();
      } else await page.goto(`/p/${readerToken}?lang=pt-BR`);
      const root =
        channel === 'embed' ? page.frameLocator('iframe[title="mad-dash dashboard"]') : page;
      await expect(root.locator('.echart svg').first()).toBeVisible();
      await expect(root.locator('.ecell-spin')).toHaveCount(0);
      const gate = new Promise<void>((resolve) => {
        release = resolve;
      });
      await page.route('**/widgets/*/render**', async (route) => {
        await gate;
        await route.continue();
      });
      await root
        .locator('.ecell')
        .first()
        .getByRole('button', { name: 'Atualizar', exact: true })
        .click();
      const spinner = root.locator('.ecell-spin').first();
      await expect(spinner).toBeVisible();
      expect(await spinner.evaluate((el) => getComputedStyle(el).animationIterationCount)).toBe(
        'infinite',
      );
      await page.emulateMedia({ reducedMotion: 'reduce' });
      await expect
        .poll(() => spinner.evaluate((el) => parseFloat(getComputedStyle(el).animationDuration)))
        .toBeLessThanOrEqual(0.00002);
      expect(await spinner.evaluate((el) => getComputedStyle(el).animationIterationCount)).toBe(
        '1',
      );
      await page.screenshot({
        path: testInfo.outputPath(`reduced-motion-${channel}.png`),
        mask: channel === 'embed' ? [page.locator('input[name="token"]')] : [],
      });
      release();
      await expect(root.locator('.ecell-spin')).toHaveCount(0);
      await expect(root.locator('.echart svg').first()).toBeVisible();
      await page.unroute('**/widgets/*/render**');
    }
    expect(errors).toEqual([]);
  } finally {
    release();
    await page.unrouteAll({ behavior: 'wait' });
    await request.delete(`${apiUrl}/api/v1/dashboards/${dashboard}/public-link`, { headers });
    expect(
      (await request.delete(`${apiUrl}/api/v1/dashboards/${dashboard}`, { headers })).ok(),
    ).toBe(true);
  }
});
