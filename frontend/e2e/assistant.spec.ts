// The chat against the real server, with a language model that is a script
// (e2e/fake-model.mjs). Run with `npm run test:e2e:assistant`.
import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { DEMO_EMAIL, DEMO_PASSWORD } from './helpers';

const api = process.env.PLAYWRIGHT_API_URL ?? '';

let token = '';
let board = '';

async function call<T>(
  request: APIRequestContext,
  method: string,
  path: string,
  data?: unknown,
): Promise<T> {
  const response = await request.fetch(`${api}/api/v1${path}`, {
    method,
    data,
    headers: token === '' ? {} : { Authorization: `Bearer ${token}` },
  });
  expect(response.ok(), `${method} ${path}: ${response.status()}`).toBe(true);

  return ((await response.json()) as { data: T }).data;
}

/** The number of the version that readers see. */
async function published(request: APIRequestContext): Promise<number> {
  return (await call<{ publishedVersion: number }>(request, 'GET', `/dashboards/${board}`))
    .publishedVersion;
}

async function ask(page: Page, text: string): Promise<void> {
  await page.getByLabel('Message to the assistant').fill(text);
  await page.keyboard.press('Enter');
}

test.beforeAll(async ({ request }) => {
  token = (
    await call<{ token: string }>(request, 'POST', '/auth/login', {
      email: DEMO_EMAIL,
      password: DEMO_PASSWORD,
    })
  ).token;
  const boards = await call<{ ulid: string; name: string }[]>(request, 'GET', '/dashboards');
  board = boards.find(({ name }) => name === 'Sales Demo')?.ulid ?? '';
  await call(request, 'PUT', '/me/llm-keys/openrouter', { key: 'sk-or-v1-not-a-key' });
});

test.beforeEach(async ({ page, request }) => {
  // Another try begins as the first one did.
  await call(request, 'PUT', '/ai/settings', { readable: false });
  // A draft with nothing new would not make another version.
  await call(request, 'PATCH', `/dashboards/${board}`, { description: `Changed ${Date.now()}` });
  await page.addInitScript((value: string) => {
    window.sessionStorage.setItem('md.session.token', value);
    // Only the first time: that the chat is open has to outlive a reload.
    if (window.localStorage.getItem('md.ui') !== null) return;
    window.localStorage.setItem('md.locale', 'en');
    window.localStorage.setItem('md.ui', JSON.stringify({ state: { locale: 'en' }, version: 0 }));
  }, token);
  await page.goto('/dashboards');
  await page.getByRole('button', { name: 'AI assistant' }).click();
  await ask(page, 'Which dashboards are there?');

  // The tool ran, and what it gave is in its chip.
  const chat = page.getByTestId('message-list');
  await expect(chat.getByText('I looked, and Sales Demo is there.')).toBeVisible();
  await chat.getByTitle('list_dashboards').click();
  await expect(chat.locator('pre').filter({ hasText: '"Sales Demo"' })).toBeVisible();
});

test('publishes only after the person approves, even if the page was loaded again', async ({
  page,
  request,
}) => {
  const before = await published(request);
  await ask(page, 'Publish it');

  const card = page.getByTestId('approval-card');
  await expect(card.getByText('Sales Demo', { exact: true })).toBeVisible();
  expect(await published(request)).toBe(before);

  await page.reload();
  await expect(card.getByText('Sales Demo', { exact: true })).toBeVisible();
  await expect(page.getByTestId('message-list').getByTitle('publish_dashboard')).toBeVisible();
  expect(await published(request)).toBe(before);

  await card.getByRole('button', { name: 'Approve' }).click();
  await expect(page.getByText('It is published.')).toBeVisible();
  await expect(card).toHaveCount(0);
  expect(await published(request)).toBe(before + 1);

  // Nothing waits any more, and the approval is not there to be given again.
  await page.reload();
  await expect(page.getByText('It is published.')).toBeVisible();
  await expect(card).toHaveCount(0);
});

test('does not publish what the person refuses', async ({ page, request }) => {
  const before = await published(request);
  await ask(page, 'Publish it');

  const card = page.getByTestId('approval-card');
  await card.getByRole('button', { name: 'Reject' }).click();
  await expect(page.getByText('As you wish. Nothing was published.')).toBeVisible();
  await expect(card).toHaveCount(0);
  expect(await published(request)).toBe(before);
});

test('tells who reads the chat before anything is written, and shows only that part', async ({
  page,
  request,
}) => {
  const notice = page.getByTestId('assistant-notice');
  await expect(notice).toHaveText(/how many questions you ask, and not what you write/);

  await call(request, 'PUT', '/ai/settings', { readable: true });
  await page.reload();
  await expect(notice).toHaveText('Administrators of the organization can read this conversation.');
  await ask(page, 'And now, which ones?');
  const chat = page.getByTestId('message-list');
  await expect(chat.getByText('I looked, and Sales Demo is there.')).toHaveCount(2);
  await chat.getByRole('button', { name: 'Bad answer' }).last().click();
  await page.getByLabel('What was wrong? (optional)').fill('There are more.');
  await Promise.all([
    page.waitForResponse((response) =>
      Boolean(response.request().postData()?.includes('There are more.')),
    ),
    page.keyboard.press('Enter'),
  ]);

  await page.goto('/settings/assistant');
  // It began before people were told, so its title is not shown.
  await page.getByRole('button', { name: /Untitled/ }).first().click();
  const conversation = page.getByRole('dialog');
  await expect(conversation.getByText('And now, which ones?')).toBeVisible();
  await expect(conversation.getByText('Bad answers: There are more.')).toBeVisible();
  await expect(conversation.getByText('Which dashboards are there?')).toHaveCount(0);
});
