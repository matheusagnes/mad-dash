import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test.use({ locale: 'pt-BR' });

test('personal onboarding intent survives reload and leads to the existing workflows', async ({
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
  const initial = (await (await request.get(`${apiUrl}/api/v1/onboarding`, { headers })).json())
    .data;
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  try {
    expect(
      (
        await request.post(`${apiUrl}/api/v1/onboarding/intent`, {
          headers,
          data: { intent: null },
        })
      ).ok(),
    ).toBe(true);
    await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto('/primeiros-passos');
    const business = page.getByRole('radio', { name: 'Acompanhar meu negócio' });
    const embed = page.getByRole('radio', { name: 'Entregar no meu sistema' });
    await expect(business).not.toBeChecked();
    await expect(embed).not.toBeChecked();
    await business.click();
    await expect(page.getByRole('link', { name: 'Escolher um kit de negócio' })).toBeVisible();
    await page.getByRole('link', { name: 'Escolher um kit de negócio' }).click();
    await expect(page).toHaveURL(/\/kits$/);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await page.goto('/primeiros-passos');
    await expect(business).toBeChecked();
    await embed.click();
    await expect(page.getByRole('link', { name: 'Abrir assistente de integração' })).toBeVisible();
    await page.reload();
    await expect(embed).toBeChecked();
    const region = page.getByRole('region', { name: 'Como você quer usar a plataforma?' });
    expect(
      (
        await new AxeBuilder({ page })
          .include('[aria-labelledby="onboarding-intent-title"]')
          .analyze()
      ).violations,
    ).toEqual([]);
    await page.screenshot({ path: testInfo.outputPath('intent-desktop.png'), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(region).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    expect(
      (
        await new AxeBuilder({ page })
          .include('[aria-labelledby="onboarding-intent-title"]')
          .analyze()
      ).violations,
    ).toEqual([]);
    await page.screenshot({ path: testInfo.outputPath('intent-mobile.png'), fullPage: true });
    await page.getByRole('link', { name: 'Abrir assistente de integração' }).click();
    await expect(page).toHaveURL(/\/settings\/integrations$/);
    await expect(page.locator('#integration-title')).toBeVisible();
    const saved = (await (await request.get(`${apiUrl}/api/v1/onboarding`, { headers })).json())
      .data;
    expect(saved.intent).toBe('embed');
    expect(saved.steps).toEqual(initial.steps);
    expect(saved.done).toEqual(initial.done);
    await page.goto('/primeiros-passos');
    await page.getByRole('button', { name: 'Decidir depois' }).click();
    await expect(embed).not.toBeChecked();
    await page.reload();
    await expect(embed).not.toBeChecked();
    expect(errors).toEqual([]);
  } finally {
    expect(
      (
        await request.post(`${apiUrl}/api/v1/onboarding/intent`, {
          headers,
          data: { intent: initial.intent },
        })
      ).ok(),
    ).toBe(true);
  }
});
