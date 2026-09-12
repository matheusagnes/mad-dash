// Second segment: run after recording and starting the downloaded portal locally.
import { chromium, expect } from '@playwright/test';
import { readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
const output = path.resolve(process.env.TUTORIAL_OUTPUT || '/tmp/mad-dash-product-tutorials');
const recordings = JSON.parse(await readFile(path.join(output, 'recordings.json'), 'utf8'));
const config = JSON.parse(await readFile(path.join(output, 'portal/config.json'), 'utf8'));
const browser = await chromium.launch();
const context = await browser.newContext({
  viewport: { width: 1440, height: 1000 },
  recordVideo: { dir: output, size: { width: 1440, height: 1000 } },
});
const page = await context.newPage();
page.setDefaultTimeout(15000);
const start = Date.now();
const cues = [];
const errors = [];
page.on('pageerror', (error) => errors.push(error.message));
const cue = async (pt, en, delay = 3500) => {
  cues.push({ at: (Date.now() - start) / 1000, pt, en });
  await new Promise((resolve) => setTimeout(resolve, delay));
};
try {
  await page.goto('http://127.0.0.1:4000');
  await expect(page.getByRole('button', { name: 'Open customer A' })).toBeVisible();
  await cue(
    'Após configurar o backend e iniciar os dois servidores, abra o portal local.',
    'After configuring the backend and starting both servers, open the local portal.',
  );
  await page.getByRole('button', { name: 'Open customer A' }).click();
  const frame = page.frameLocator('iframe');
  await expect(frame.getByText('customer-a', { exact: true })).toBeVisible();
  await expect(frame.getByText('200', { exact: true })).toBeVisible();
  await expect(frame.getByText('customer-b', { exact: true })).toHaveCount(0);
  await cue(
    'O cliente A vê 200. Seu identificador foi escolhido no servidor.',
    'Customer A sees 200. The customer identifier was selected on the server.',
  );
  // Verify both browser-body spoofing and a locked query parameter against the
  // actual downloaded broker and embed API. Credentials never enter the video.
  const spoof = await page.request.post('http://127.0.0.1:4000/api/embed-session', {
    headers: { Origin: 'http://127.0.0.1:4000' },
    data: { customer: 'customer-b', params: { customer: 'customer-b' }, dashboard: 'foreign' },
  });
  expect(spoof.ok()).toBe(true);
  const token = (await spoof.json()).token;
  const embedded = await page.request.get(
    `${config.baseUrl}/api/embed/v1/dashboards/${config.dashboard}`,
    { headers: { Authorization: `Bearer ${token}` } },
  );
  expect(embedded.ok()).toBe(true);
  const data = (await embedded.json()).data;
  const widget = data.layout.items[0].widget;
  const rendered = await page.request.get(
    `${config.baseUrl}/api/embed/v1/widgets/${widget}/render?params=${encodeURIComponent(JSON.stringify({ customer: 'customer-b' }))}`,
    { headers: { Authorization: `Bearer ${token}` } },
  );
  expect(rendered.ok()).toBe(true);
  const result = JSON.stringify((await rendered.json()).data);
  expect(result).toContain('customer-a');
  expect(result).not.toContain('customer-b');
  await page.reload();
  await expect(page.frameLocator('iframe').getByText('200', { exact: true })).toBeVisible();
  await cue(
    'Recarregar mantém o cliente correto, inclusive quando a resposta usa cache.',
    'Reloading preserves the correct customer, including cached responses.',
  );
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page.locator('iframe')).toHaveCount(0);
  const refused = await page.request.post('http://127.0.0.1:4000/api/embed-session', {
    headers: { Origin: 'http://127.0.0.1:4000' },
  });
  expect(refused.status()).toBe(401);
  await cue(
    'Sair remove o painel e bloqueia novos tokens. Os já emitidos expiram em até cinco minutos.',
    'Signing out removes the dashboard and blocks new tokens. Existing tokens expire within five minutes.',
    4500,
  );
  await page.getByRole('button', { name: 'Open customer B' }).click();
  await expect(page.frameLocator('iframe').getByText('customer-b', { exact: true })).toBeVisible();
  await expect(page.frameLocator('iframe').getByText('100', { exact: true })).toBeVisible();
  await expect(page.frameLocator('iframe').getByText('customer-a', { exact: true })).toHaveCount(0);
  await cue(
    'O cliente B vê 100. Substitua os botões de demonstração pelo login real do seu produto.',
    'Customer B sees 100. Replace these demo buttons with your product’s real authentication.',
    4500,
  );
  expect(errors).toEqual([]);
  await page.screenshot({ path: path.join(output, 'customer-embed.png') });
  const video = page.video();
  await context.close();
  const segment = { name: 'customer-embed-portal', source: await video.path(), cues };
  await writeFile(
    path.join(output, 'recordings.json'),
    JSON.stringify([...recordings.filter((item) => item.name !== segment.name), segment], null, 2),
  );
  console.log(
    'Portal recording passed: A=200, B=100, spoofing refused, reload and sign-out verified.',
  );
} catch (error) {
  await page.screenshot({
    path: path.join(output, 'portal-recording-failure.png'),
    fullPage: true,
  });
  await context.close();
  throw error;
} finally {
  await browser.close();
}
