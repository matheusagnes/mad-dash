import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

test('who has just arrived connects a database, asks, makes a dashboard and shares it, by the keyboard', async ({
  page,
  request,
  browser,
}, testInfo) => {
  const demo = { Authorization: `Bearer ${await demoToken(request)}` };
  const known = (await (await request.get('/api/v1/datasources', { headers: demo })).json()).data;
  const { database } = known.find((one: { engine: string }) => one.engine === 'sqlite');

  await useEnglishLocale(page);
  await page.goto('/register');
  await page.getByLabel('Name', { exact: true }).fill('Ana');
  await page.getByLabel('Organization name').fill('Corner shop');
  await page.getByLabel('Email').fill(`first-question-${Date.now()}@example.test`);
  await page.getByLabel('Password', { exact: true }).fill('a-long-Passw0rd');
  await page.getByLabel('Confirm password').fill('a-long-Passw0rd');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/getting-started/);

  // Nothing is connected: each place where a question starts says where to do it.
  await page.goto('/explore');
  await page.getByRole('link', { name: 'Connect a database' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Shop');
  await page.getByRole('radio', { name: 'SQLite' }).click();
  await page.getByLabel('File path').fill(database);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/connections\/[0-9a-z]{26}$/);

  // The only connection is already chosen, and the focus goes on with the page.
  await page.goto('/explore');
  await page.getByRole('button', { name: 'orders' }).press('Enter');
  await expect(page.getByRole('heading', { name: 'Explore' })).toBeVisible();
  await expect(page.getByRole('main')).toBeFocused();
  await page.getByRole('button', { name: 'Start over' }).press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  await page.getByRole('button', { name: 'orders' }).press('Enter');
  await page.getByRole('button', { name: 'Compare the top 10 groups' }).press('Enter');
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('What to measure').selectOption({ label: 'Sum of Total' });
  await dialog.getByLabel('Compare by').selectOption({ label: 'Status' });
  await dialog.getByRole('button', { name: 'Create analysis' }).press('Enter');
  await page.getByRole('button', { name: 'Save analysis' }).press('Enter');
  await dialog.getByLabel('Name').fill('Total by status');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/widgets\/[0-9a-z]{26}\/edit$/);
  // The model that was saved with it has the names of the question.
  await expect(page.getByText('Sum of Total').first()).toBeVisible();

  await page.goto('/getting-started');
  await page.getByRole('button', { name: 'Skip for now' }).click();
  await page.getByRole('button', { name: 'New dashboard' }).press('Enter');
  await dialog.getByLabel('Name').fill('My shop');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/dashboards\/[0-9a-z]{26}\/edit$/);
  const add = page.getByRole('button', { name: 'Add analysis' }).first();
  await add.press('Enter');
  await page.keyboard.press('Escape');
  await expect(add).toBeFocused();
  await add.press('Enter');
  await dialog.getByRole('button', { name: /Total by status/ }).press('Enter');
  await dialog.getByRole('button', { name: 'Add', exact: true }).press('Enter');
  await expect(page.locator('[data-widget]').getByText('Total by status')).toBeVisible();
  await page.getByRole('button', { name: 'Publish' }).press('Enter');
  await expect(dialog.getByText('No changes since the last version.')).toHaveCount(0);
  await dialog.getByRole('textbox').press('Enter');
  await expect(page.getByText('Version 1 published.')).toBeVisible();
  await page.getByRole('button', { name: 'Done', exact: true }).press('Enter');

  const share = page.getByRole('button', { name: 'Share' });
  await share.press('Enter');
  await dialog.getByRole('button', { name: 'Create public link' }).press('Enter');
  const address = await dialog.getByLabel('Public URL').inputValue();
  await page.keyboard.press('Escape');
  await expect(share).toBeFocused();

  const visitor = await browser.newPage({ locale: 'en' });
  await visitor.goto(new URL(address).pathname);
  await expect(visitor.getByRole('heading', { name: 'My shop' })).toBeVisible();
  await expect(visitor.getByText('Total by status')).toBeVisible();
  await visitor.screenshot({ path: testInfo.outputPath('visitor.png') });
  await visitor.close();
});

test('on a phone what was just done does not cover the buttons of a dialog', async ({
  page,
  request,
}) => {
  await injectDemoSession(page, request);
  await useEnglishLocale(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/getting-started');
  await page.getByRole('button', { name: 'Skip for now' }).click();
  await page.getByRole('button', { name: 'New dashboard' }).first().click();
  const cancel = page.getByRole('dialog').getByRole('button', { name: 'Cancel' });
  await expect(cancel).toBeVisible();
  const toast = page.locator('[data-sonner-toast]');
  await expect(toast).toBeInViewport({ ratio: 1 });
  const [note, button] = [await toast.boundingBox(), await cancel.boundingBox()];
  expect(note!.y + note!.height).toBeLessThan(button!.y);
});
