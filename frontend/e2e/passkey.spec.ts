import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

// A browser gives no passkey to a page at an IP address.
test.use({ locale: 'pt-BR', baseURL: process.env.NAMED_STUDIO_URL });

test('a passkey of the device opens the account, until it is removed', async ({
  page,
  context,
}) => {
  const devtools = await context.newCDPSession(page);
  await devtools.send('WebAuthn.enable');
  await devtools.send('WebAuthn.addVirtualAuthenticator', {
    options: {
      protocol: 'ctap2',
      transport: 'internal',
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
  const leave = async () => {
    await page.evaluate(() => {
      localStorage.clear();
      sessionStorage.clear();
    });
    await page.goto('/login');
  };
  const passkey = page.getByRole('button', { name: 'Entrar com chave de acesso' });

  await page.goto('/login');
  await page.getByLabel('E-mail').fill('monitor-owner@example.test');
  await page.getByLabel('Senha').fill('local-monitoring-demo');
  await expect(passkey).toHaveCount(0);
  await page.getByRole('button', { name: 'Entrar', exact: true }).click();
  await expect(page).not.toHaveURL(/login/);

  await page.goto('/settings/account');
  const add = page.getByRole('button', { name: 'Adicionar chave de acesso' });
  await add.click();
  await page.getByLabel('Nome, para reconhecer depois').fill('Notebook do trabalho');
  await page.getByLabel('Senha atual').last().fill('local-monitoring-demo');
  await add.click();
  const remove = page.getByRole('button', { name: 'Remover Notebook do trabalho' });
  await expect(remove).toBeVisible();
  const { violations } = await new AxeBuilder({ page }).include('main').analyze();
  expect(violations).toEqual([]);

  // The device refuses to keep a second one of the same account.
  await add.click();
  await page.getByLabel('Senha atual').last().fill('local-monitoring-demo');
  await add.click();
  await expect(
    page.getByText('Este aparelho já tem uma chave de acesso da sua conta.'),
  ).toBeVisible();

  await leave();
  await expect(passkey).toBeVisible();
  await passkey.click();
  await expect(page).not.toHaveURL(/login/);

  await page.goto('/settings/account');
  await remove.click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Remover', exact: true }).click();
  await expect(remove).toHaveCount(0);
});
