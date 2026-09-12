import { execFileSync } from 'node:child_process';
import { writeFile } from 'node:fs/promises';
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

test('operator distinguishes copy age, rehearsal outcome and invalid evidence using the real API', async ({
  page,
}, testInfo) => {
  expect(process.env.PLAYWRIGHT_PROCESS_ACTIVITY_REVIEW).toBe('1');
  const stamp = (raw: string) =>
    execFileSync(
      'docker',
      [
        'exec',
        '-i',
        'mad-dash-process-ui-review',
        'php',
        '-r',
        "if (getenv('APP_ENV') !== 'testing' || getenv('MD_PROCESS_ACTIVITY_REVIEW') !== '1' || getenv('MD_RECOVERY_STATUS_FILE') !== '/tmp/recovery-review.json') exit(1); file_put_contents('/tmp/recovery-review.json', stream_get_contents(STDIN));",
      ],
      { input: raw },
    );
  const now = Math.floor(Date.now() / 1000) * 1000;
  const date = (age: number) => new Date(now - age * 3600000).toISOString().replace('.000Z', 'Z');
  const record = {
    format: 1,
    checked_at: date(0),
    backup_created_at: date(1),
    backup_manifest_sha256: 'a'.repeat(64),
    drill: null as null | { finished_at: string; passed: boolean },
  };
  try {
    stamp(JSON.stringify(record));
    await page.addInitScript(() => localStorage.setItem('i18nextLng', 'pt-BR'));
    await page.goto('/operations/runtime');
    await page.getByLabel('Chave de métricas').fill('process-ui-isolated-test-key');
    await page.getByRole('button', { name: 'Consultar processos' }).click();
    await expect(page.getByText('Cópia registrada recente', { exact: true })).toBeVisible();
    await expect(page.getByText('Sem ensaio associado', { exact: true })).toBeVisible();
    record.drill = { passed: true, finished_at: date(0) };
    stamp(JSON.stringify(record));
    await page.getByRole('button', { name: 'Atualizar', exact: true }).click();
    await expect(page.getByText('Ensaio aprovado', { exact: true })).toBeVisible();
    for (const width of [1440, 390, 320]) {
      await page.setViewportSize({ width, height: 1000 });
      await expect
        .poll(() => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
        .toBe(true);
      const axe = await new AxeBuilder({ page }).analyze();
      expect(axe.violations).toEqual([]);
      await writeFile(testInfo.outputPath(`axe-${width}.json`), JSON.stringify(axe, null, 2));
      await page
        .getByRole('region', { name: 'Backup e restauração' })
        .screenshot({ path: testInfo.outputPath(`recovery-${width}.png`) });
    }
    record.backup_created_at = date(800);
    record.drill.finished_at = date(790);
    stamp(JSON.stringify(record));
    await page.getByRole('button', { name: 'Atualizar', exact: true }).click();
    await expect(page.getByText('Cópia registrada antiga', { exact: true })).toBeVisible();
    await expect(page.getByText('Ensaio aprovado, mas antigo', { exact: true })).toBeVisible();
    record.drill.passed = false;
    stamp(JSON.stringify(record));
    await page.getByRole('button', { name: 'Atualizar', exact: true }).click();
    await expect(page.getByText('Ensaio não aprovado', { exact: true })).toBeVisible();
    await page
      .getByRole('region', { name: 'Backup e restauração' })
      .screenshot({ path: testInfo.outputPath('recovery-failed-320.png') });
    stamp('invalid private content');
    await page.getByRole('button', { name: 'Atualizar', exact: true }).click();
    await expect(page.getByText('Sem evidência válida', { exact: true })).toBeVisible();
    await expect(page.getByText('Ensaio não aprovado', { exact: true })).toHaveCount(0);
    await expect(page.getByText('invalid private content')).toHaveCount(0);
    await page.getByRole('button', { name: 'Limpar acesso e resultados' }).click();
    await expect(page.getByRole('region', { name: 'Backup e restauração' })).toHaveCount(0);
  } finally {
    execFileSync('docker', [
      'exec',
      'mad-dash-process-ui-review',
      'rm',
      '-f',
      '/tmp/recovery-review.json',
    ]);
  }
});
