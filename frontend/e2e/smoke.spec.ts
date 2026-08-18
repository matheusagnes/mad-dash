import { expect, test } from '@playwright/test';

test('unauthenticated visitor is redirected to the login screen', async ({ page }) => {
  await page.goto('/');
  await expect(page).toHaveURL(/\/login$/);
  // pt-BR is the default locale.
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
});

test('embed entry renders the connecting screen', async ({ page }) => {
  await page.goto('/embed.html');
  await expect(page.locator('.embed-boot')).toBeVisible();
});
