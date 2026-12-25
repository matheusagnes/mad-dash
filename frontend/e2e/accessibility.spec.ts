import { writeFile } from 'node:fs/promises';
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

for (const theme of ['light', 'dark'] as const) {
  test(`core journeys have accessible names and contrast in ${theme} mode`, async ({
    page,
    request,
  }, testInfo) => {
    test.setTimeout(60_000);
    await useEnglishLocale(page);
    await page.addInitScript((theme) => {
      localStorage.setItem(
        'md.ui',
        JSON.stringify({ state: { theme, sidebarCollapsed: false, locale: 'en' }, version: 0 }),
      );
    }, theme);
    const scan = async (name: string) => {
      await expect(page.locator('.animate-spin:visible, .animate-pulse:visible')).toHaveCount(0);
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await expect(page.locator('html')).toHaveAttribute('lang', 'en');
      await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
      await page.evaluate(() => document.fonts.ready);
      const result = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice'])
        .analyze();
      const report = testInfo.outputPath(`${name}-${theme}.json`);
      await writeFile(
        report,
        JSON.stringify(
          { url: page.url(), violations: result.violations, incomplete: result.incomplete },
          null,
          2,
        ),
      );
      await testInfo.attach(`${name}-${theme}`, { path: report, contentType: 'application/json' });
      await page.screenshot({
        path: testInfo.outputPath(`${name}-${theme}.png`),
        animations: 'disabled',
      });
      expect
        .soft(
          result.violations.map(({ id, nodes }) => ({
            id,
            nodes: nodes.map(({ target, failureSummary }) => ({ target, failureSummary })),
          })),
          name,
        )
        .toEqual([]);
    };
    await page.goto('/login');
    await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible();
    await scan('login');
    for (const input of await page.getByRole('textbox').all()) {
      const references = await input.getAttribute('aria-describedby');
      for (const id of references?.split(/\s+/).filter(Boolean) ?? [])
        expect(await page.evaluate((id) => document.getElementById(id) !== null, id)).toBe(true);
    }
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
    await expect(page.locator('input[type="email"]')).toBeFocused();
    await expect(page.locator('input[type="email"]')).toHaveAccessibleDescription(
      'Enter a valid email',
    );
    await scan('login-errors');
    await injectDemoSession(page, request);
    const headers = { Authorization: `Bearer ${await demoToken(request)}` };
    const dashboards = (await (await request.get('/api/v1/dashboards', { headers })).json()).data;
    const dashboard = dashboards.find((entry: { name: string }) => entry.name === 'Sales Demo');
    for (const [name, route] of [
      ['home', '/home'],
      ['dashboard', `/dashboards/${dashboard.ulid}`],
      ['analysis', '/widgets/new'],
      ['settings', '/settings/team'],
    ]) {
      await page.goto(route);
      await expect(page.getByRole('main').getByRole('heading').first()).toBeVisible();
      await scan(name);
    }
  });
}

test('keyboard users skip navigation, scroll results and change the document language', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  await page.goto('/home');
  await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible();
  const skip = page.getByRole('link', { name: 'Skip to content', exact: true });
  await page.keyboard.press('Tab');
  await expect(skip).toBeFocused();
  await expect(skip).toBeInViewport();
  await skip.screenshot({ path: testInfo.outputPath('skip-link.png') });
  await page.keyboard.press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  await page.keyboard.press('Tab');
  expect(
    await page.getByRole('main').evaluate((main) => main.contains(document.activeElement)),
  ).toBe(true);

  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const dashboards = (await (await request.get('/api/v1/dashboards', { headers })).json()).data;
  const dashboard = dashboards.find((entry: { name: string }) => entry.name === 'Sales Demo');
  await page.goto(`/dashboards/${dashboard.ulid}`);
  for (const selector of ['.tbl-scroll', '.pvt-scroll']) {
    const region = page.locator(selector).first();
    await expect(region).toBeVisible();
    await expect(region).toHaveAttribute('tabindex', '0');
    await region.focus();
    const before = await region.evaluate((element) => ({
      x: element.scrollLeft,
      y: element.scrollTop,
      vertical: element.scrollHeight > element.clientHeight,
    }));
    await page.keyboard.press(before.vertical ? 'ArrowDown' : 'ArrowRight');
    await expect
      .poll(() =>
        region.evaluate(
          (element, vertical) => (vertical ? element.scrollTop : element.scrollLeft),
          before.vertical,
        ),
      )
      .toBeGreaterThan(before.vertical ? before.y : before.x);
    expect(await region.evaluate((element) => getComputedStyle(element).outlineStyle)).toBe(
      'solid',
    );
    await region.screenshot({ path: testInfo.outputPath(`${selector.slice(1)}-focus.png`) });
  }
  await page.getByRole('button', { name: 'Language', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Português (Brasil)', exact: true }).click();
  // A closing menu fades out; axe would measure its contrast mid-animation.
  await expect(page.locator('[role="menu"]')).toHaveCount(0);
  await expect(page.locator('html')).toHaveAttribute('lang', 'pt-BR');
  await expect(page.getByRole('link', { name: 'Pular para o conteúdo', exact: true })).toHaveCount(
    1,
  );

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/home');
  await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible();
  await page.keyboard.press('Tab');
  await expect(skip).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
