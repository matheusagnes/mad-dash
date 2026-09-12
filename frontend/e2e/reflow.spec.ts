import { writeFile } from 'node:fs/promises';
import { expect, test, type Locator } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('core pages reflow at equivalent 200 and 400 percent viewport sizes', async ({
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
  const sources = (await (await request.get(`${apiUrl}/api/v1/datasources`, { headers })).json())
    .data;
  const dashboard = (
    await (
      await request.get(`${apiUrl}/api/v1/dashboards/${dashboards[0].ulid}`, { headers })
    ).json()
  ).data;
  const widget = dashboard.layout.items.find((item: { widget?: string }) => item.widget).widget;
  await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
  const reports: unknown[] = [];
  for (const [width, height] of [
    [640, 512],
    [320, 256],
  ]) {
    await page.setViewportSize({ width, height });
    for (const [name, route] of [
      ['home', '/home'],
      ['onboarding', '/primeiros-passos'],
      ['kits', `/kits?datasource=${sources[0].ulid}&table=orders`],
      ['explore', `/explore?datasource=${sources[0].ulid}&table=orders`],
      ['settings', '/settings/team'],
      ['dashboard', `/dashboards/${dashboard.ulid}`],
      ['reader', `/widgets/${widget}`],
    ]) {
      await page.goto(route);
      await expect(page.getByRole('main').getByRole('heading').first()).toBeVisible();
      await expect(page.locator('.animate-spin:visible, .animate-pulse:visible')).toHaveCount(0);
      const dimensions = await page.evaluate(() => {
        const main = document.querySelector('main')!;
        const clipped = Array.from(document.querySelectorAll('header button'))
          .filter((el) => {
            const r = el.getBoundingClientRect();
            return r.width > 0 && r.height > 0 && (r.left < -1 || r.right > innerWidth + 1);
          })
          .map((el) => el.getAttribute('aria-label') || el.textContent);
        const overflow = Array.from(main.querySelectorAll('*'))
          .filter((el) => {
            const r = el.getBoundingClientRect();
            return (
              r.width > 0 &&
              r.right > innerWidth + 1 &&
              !el.closest('table,svg,.tbl-scroll,.pvt-scroll')
            );
          })
          .slice(0, 12)
          .map((el) => ({
            tag: el.tagName,
            class: el.className,
            text: el.textContent?.slice(0, 70),
          }));
        return {
          pageWidth: document.documentElement.scrollWidth,
          mainWidth: main.clientWidth,
          mainScrollWidth: main.scrollWidth,
          clipped,
          overflow,
        };
      });
      reports.push({ name, width, height, dimensions });
      expect.soft(dimensions.clipped, `${name} header at ${width}`).toEqual([]);
      expect
        .soft(
          dimensions.mainScrollWidth,
          `${name} main at ${width}: ${JSON.stringify(dimensions.overflow)}`,
        )
        .toBeLessThanOrEqual(dimensions.mainWidth + 1);
      await page.screenshot({ path: testInfo.outputPath(`${name}-${width}.png`) });
    }
  }
  await writeFile(testInfo.outputPath('reflow.json'), JSON.stringify(reports, null, 2));
});

test('guided question controls remain reachable by keyboard at 320 by 256', async ({
  page,
  request,
}, testInfo) => {
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
  const login = await request.post(`${apiUrl}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  expect(login.ok()).toBe(true);
  const { token } = (await login.json()).data;
  const sources = (
    await (
      await request.get(`${apiUrl}/api/v1/datasources`, {
        headers: { Authorization: `Bearer ${token}` },
      })
    ).json()
  ).data;
  await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
  await page.setViewportSize({ width: 320, height: 256 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto(`/explore?datasource=${sources[0].ulid}&table=orders`);
  const trigger = page.getByRole('button', { name: 'Acompanhar ao longo do tempo', exact: true });
  await expect(trigger).toBeVisible();
  await page.keyboard.press('Tab');
  await expect(
    page.getByRole('link', { name: 'Pular para o conteúdo', exact: true }),
  ).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  const tabTo = async (target: Locator) => {
    for (let i = 0; i < 80; i++) {
      if (await target.evaluate((el) => el === document.activeElement)) break;
      await page.keyboard.press('Tab');
    }
    await expect(target).toBeFocused();
    await expect(target).toBeInViewport();
  };
  const choose = async (target: Locator, value: string) => {
    await tabTo(target);
    // Native select type-ahead uses real key events. Headless Chromium on macOS
    // does not drive the platform popup with ArrowDown (also reproduced in plain HTML).
    const label = await target.locator(`option[value="${value}"]`).textContent();
    expect(label).toBeTruthy();
    await page.keyboard.type(label!);
    await page.keyboard.press('Enter');
    await expect(target).toHaveValue(value);
  };
  await tabTo(trigger);
  await page.keyboard.press('Space');
  const dialog = page.getByRole('dialog', { name: 'O que você quer descobrir?' });
  await expect(dialog).toBeVisible();
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  expect(
    await dialog.evaluate((el) => parseFloat(getComputedStyle(el).animationDuration)),
  ).toBeLessThanOrEqual(0.00002);
  await choose(dialog.getByRole('combobox', { name: 'O que medir' }), 'sum_total');
  await choose(dialog.getByRole('combobox', { name: 'Qual data usar' }), 'order_date');
  await tabTo(dialog.getByRole('button', { name: 'Gerar análise' }));
  await expect(dialog.getByRole('button', { name: 'Gerar análise' })).toBeEnabled();
  await page.screenshot({ path: testInfo.outputPath('guided-keyboard-320.png') });
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(trigger).toBeFocused();

  await page.keyboard.press('Space');
  await choose(dialog.getByRole('combobox', { name: 'O que medir' }), 'sum_total');
  await choose(dialog.getByRole('combobox', { name: 'Qual data usar' }), 'order_date');
  await tabTo(dialog.getByRole('button', { name: 'Gerar análise' }));
  const preview = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/v1/widgets/preview' &&
      response.request().method() === 'POST',
  );
  await page.keyboard.press('Enter');
  const response = await preview;
  expect(response.ok()).toBe(true);
  expect((await response.json()).data.block.series[0].points).toEqual([5980, 6400, 6820]);
  await expect(page.getByRole('main')).toBeFocused();
  await page.keyboard.press('Tab');
  expect(
    await page.getByRole('main').evaluate((main) => main.contains(document.activeElement)),
  ).toBe(true);
});
