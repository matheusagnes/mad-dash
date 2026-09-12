import { expect, request as createRequest, test } from '@playwright/test';

for (const width of [1440, 390, 320]) {
  test(`page navigation continues in content at ${width}px`, async ({
    page,
    request,
  }, testInfo) => {
    const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
    const response = await request.post(`${apiUrl}/api/v1/auth/login`, {
      data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
    });
    expect(response.ok()).toBe(true);
    const { token } = (await response.json()).data;
    try {
      await page.addInitScript((token) => {
        sessionStorage.setItem('md.session.token', token);
        localStorage.setItem(
          'md.ui',
          JSON.stringify({
            state: {
              theme: 'light',
              locale: 'en',
              sidebarCollapsed: false,
            },
            version: 0,
          }),
        );
      }, token);
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/home');
      const main = page.getByRole('main');
      await expect(main.getByRole('heading', { level: 1 })).toBeVisible();
      await page.keyboard.press('Tab');
      await expect(page.getByRole('link', { name: 'Skip to content', exact: true })).toBeFocused();
      const openNavigation = async () => {
        if (width < 1024) {
          const trigger = page.getByRole('button', { name: 'Open menu', exact: true });
          await trigger.focus();
          await page.keyboard.press('Enter');
          return page.getByRole('dialog');
        }
        return page.getByRole('complementary');
      };
      const nav = await openNavigation();
      const analyses = nav.getByRole('link', { name: 'Analyses', exact: true });
      await analyses.focus();
      await page.keyboard.press('Enter');
      await expect(page).toHaveURL(/\/widgets$/);
      await expect(main.getByRole('heading', { level: 1 })).toBeVisible();
      await expect(main.getByRole('heading', { level: 3 }).first()).toBeVisible();
      await expect(page.getByRole('dialog')).toHaveCount(0);
      expect(await main.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(
        true,
      );
      await expect(main).toBeFocused();
      await page.keyboard.press('Tab');
      expect(await main.evaluate((element) => element.contains(document.activeElement))).toBe(true);
      await page.screenshot({ path: testInfo.outputPath(`navigation-${width}.png`) });

      await page.goBack();
      await expect(page).toHaveURL(/\/home$/);
      await expect(main).toBeFocused();
      if (width < 1024) {
        await openNavigation();
        await page.keyboard.press('Escape');
        await expect(page.getByRole('dialog')).toHaveCount(0);
        await expect(page.getByRole('button', { name: 'Open menu', exact: true })).toBeFocused();
      } else {
        await page.getByRole('button', { name: 'Collapse menu', exact: true }).click();
        const data = page.getByRole('button', { name: 'Data', exact: true });
        await data.focus();
        await page.keyboard.press('Enter');
        await page.getByRole('menuitem', { name: 'Models', exact: true }).focus();
        await page.keyboard.press('Enter');
        await expect(page).toHaveURL(/\/models$/);
        await expect(page.getByRole('menu')).toHaveCount(0);
        await expect(main).toBeFocused();
      }
      const help = page.getByRole('button', { name: 'Help', exact: true });
      await help.focus();
      await page.keyboard.press('Enter');
      await page.getByRole('menuitem', { name: 'Getting started', exact: true }).focus();
      await page.keyboard.press('Enter');
      await expect(page).toHaveURL(/\/primeiros-passos$/);
      await expect(page.getByRole('menu')).toHaveCount(0);
      await expect(main).toBeFocused();
    } finally {
      // A timed-out test may already have disposed its fixture request context.
      const cleanup = await createRequest.newContext();
      try {
        const logout = await cleanup.post(`${apiUrl}/api/v1/auth/logout`, {
          headers: { Authorization: `Bearer ${token}` },
          timeout: 5000,
        });
        expect(logout.ok()).toBe(true);
      } finally {
        await cleanup.dispose();
      }
    }
  });
}
