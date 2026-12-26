import { writeFile } from 'node:fs/promises';
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { metricsToken, tell } from './instance';

test('operator reads actual process API on desktop and phone, then clears access', async ({
  page,
  request,
}, testInfo) => {
  // The scheduler worked now, a queue twenty minutes ago, and the other one never.
  tell('seen', 'scheduler', '0s');
  tell('seen', 'default', '20m');
  expect((await request.get('/api/v1/metrics/processes')).status()).toBe(401);
  await page.addInitScript(() => localStorage.setItem('i18nextLng', 'pt-BR'));
  await page.goto('/operations/runtime');
  await expect(page.getByRole('heading', { name: 'Saúde da instalação' })).toBeVisible();
  await page.getByLabel('Chave de métricas').fill('wrong-review-key');
  await page.getByRole('button', { name: 'Consultar processos' }).click();
  await expect(page.getByRole('alert')).toContainText('Acesso não autorizado');
  await page.getByLabel('Chave de métricas').fill(metricsToken);
  await page.getByRole('button', { name: 'Consultar processos' }).click();
  await expect(page.getByText('Atividade recente', { exact: true })).toBeVisible();
  await expect(page.getByText('Sinal atrasado', { exact: true })).toBeVisible();
  await expect(page.getByText('Sem informação', { exact: true })).toBeVisible();
  await expect(page.getByLabel('Chave de métricas')).toHaveValue('');
  for (const width of [1440, 390, 320]) {
    await page.setViewportSize({ width, height: 1000 });
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth))
      .toBe(true);
    const axe = await new AxeBuilder({ page }).analyze();
    await writeFile(testInfo.outputPath(`axe-${width}.json`), JSON.stringify(axe, null, 2));
    expect(axe.violations).toEqual([]);
    await page.screenshot({
      path: testInfo.outputPath(`processes-${width}.png`),
      fullPage: true,
    });
  }
  await page.getByRole('button', { name: 'Atualizar', exact: true }).click();
  await expect(page.getByText('Atividade recente', { exact: true })).toBeVisible();
  const stores = await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]));
  expect(stores).not.toContain(metricsToken);
  await page.getByRole('button', { name: 'Limpar acesso e resultados' }).click();
  await expect(page.getByRole('article')).toHaveCount(0);
  await expect(page.getByLabel('Chave de métricas')).toBeFocused();
  await page.reload();
  await expect(page.getByRole('article')).toHaveCount(0);
  await expect(page.getByLabel('Chave de métricas')).toHaveValue('');
});
