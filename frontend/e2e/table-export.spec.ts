import { readFile } from 'node:fs/promises';
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { work } from './instance';

const ROWS = 500_000;
const SQL = `WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id + 1 FROM n WHERE id < ${ROWS})
  SELECT id, id * 7919 % 500009 AS total FROM n`;

test('a file has every row of a table, in the order of who asked', async ({
  page,
  request,
}, testInfo) => {
  const api = `${process.env.PLAYWRIGHT_API_URL}/api/v1`;
  const login = await request.post(`${api}/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  const { token } = (await login.json()).data;
  const headers = { Authorization: `Bearer ${token}` };
  const source = (await (await request.get(`${api}/datasources`, { headers })).json()).data[0];
  const created = await request.post(`${api}/widgets`, {
    headers,
    data: {
      name: 'Pedidos',
      kind: 'sql',
      dataSourceUlid: source.ulid,
      spec: { sql: SQL, display: { type: 'table' } },
    },
  });
  expect(created.ok(), await created.text()).toBe(true);
  const widget = (await created.json()).data.ulid;
  try {
    await page.addInitScript((value) => {
      sessionStorage.setItem('md.session.token', value);
    }, token);
    await page.goto(`/widgets/${widget}`);
    const total = page.getByRole('button', { name: 'total', exact: true });
    await total.click();
    await total.click();
    await expect(page.locator('.tbl tbody tr').first().locator('td').nth(1)).toHaveText('500.008');
    await page.screenshot({ path: testInfo.outputPath('reader.png') });

    await page.getByRole('button', { name: 'Exportar todas as linhas…' }).click();
    const dialog = page.getByRole('dialog', { name: 'Exportar todas as linhas' });
    await expect(dialog.getByText('Nenhum arquivo ainda')).toBeVisible();
    await dialog.getByRole('button', { name: 'Criar arquivo' }).click();
    await expect(dialog.getByText('Na fila')).toBeVisible();
    await dialog.getByText('CSV').click();
    await dialog.getByText('Sem formato').click();
    await dialog.getByRole('button', { name: 'Criar arquivo' }).click();
    await expect(dialog.getByText('Na fila')).toHaveCount(2);
    await page.screenshot({ path: testInfo.outputPath('waiting.png') });
    work();
    await expect(dialog.getByText(/^500\.000 linhas · disponível até/)).toHaveCount(2);

    const scan = await new AxeBuilder({ page }).include('[role=dialog]').analyze();
    expect(scan.violations).toEqual([]);
    await page.screenshot({ path: testInfo.outputPath('ready.png') });
    await page.evaluate(() => document.documentElement.classList.add('dark'));
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({ path: testInfo.outputPath('phone-dark.png'), animations: 'disabled' });

    const [download] = await Promise.all([
      page.waitForEvent('download'),
      dialog.getByRole('button', { name: 'Baixar Pedidos (CSV)' }).click(),
    ]);
    const lines = (await readFile(await download.path(), 'utf8')).trimEnd().split('\r\n');
    expect(lines).toHaveLength(ROWS + 1);
    expect(lines[1]).toMatch(/,500008$/);
    await dialog.getByRole('button', { name: 'Excluir Pedidos (CSV)' }).click();
    await expect(dialog.getByRole('listitem')).toHaveCount(1);
  } finally {
    await request.delete(`${api}/widgets/${widget}`, { headers });
  }
});
