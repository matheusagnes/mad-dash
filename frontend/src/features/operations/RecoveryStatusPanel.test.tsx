import { render, screen } from '@testing-library/react';
import { beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { RecoveryStatusPanel } from './RecoveryStatusPanel';
import type { RecoverySnapshot } from './recovery-status';

const record: RecoverySnapshot = {
  state: 'recent',
  createdAt: '2026-09-09T11:00:00Z',
  checkedAt: '2026-09-09T12:00:00Z',
  maxAgeHours: 48,
  drill: { state: 'unknown', finishedAt: null, maxAgeHours: 720 },
};
beforeEach(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('distinguishes a recent verified copy from a tested restore', () => {
  render(<RecoveryStatusPanel value={record} />);
  expect(screen.getByText('Cópia registrada recente')).toBeVisible();
  expect(screen.getByText('Sem ensaio associado')).toBeVisible();
  expect(screen.queryByText('Ensaio aprovado')).not.toBeInTheDocument();
  expect(screen.getByText(/Não verifica se a cópia ainda existe/)).toBeVisible();
});

it('explains an old copy and a failed rehearsal with independent next steps', () => {
  render(
    <RecoveryStatusPanel
      value={{
        ...record,
        state: 'stale',
        drill: { ...record.drill, state: 'failed', finishedAt: '2026-09-09T12:00:00Z' },
      }}
    />,
  );
  expect(screen.getByText(/Faça um novo backup/)).toBeVisible();
  expect(screen.getByText(/Revise o relatório privado/)).toBeVisible();
});

it('explains missing configuration without presenting it as a missing backup', () => {
  render(
    <RecoveryStatusPanel
      value={{ ...record, state: 'not_configured', createdAt: null, checkedAt: null }}
    />,
  );
  expect(screen.getByText('Acompanhamento não configurado')).toBeVisible();
  expect(screen.getByText(/MD_RECOVERY_STATUS_FILE/)).toBeVisible();
  expect(screen.queryByText(/Cópia criada em/)).not.toBeInTheDocument();
});
