import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '../__tests__/test-utils';
import { AlertEvaluationStatus } from './AlertEvaluationStatus';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('AlertEvaluationStatus', () => {
  it('explains partial delivery and links to the real channel settings', async () => {
    renderWithProviders(
      <AlertEvaluationStatus
        evaluation={{
          status: 'partial',
          startedAt: '2026-09-09T12:00:00Z',
          finishedAt: '2026-09-09T12:01:00Z',
          accepted: 1,
          failed: 1,
          skipped: 1,
        }}
      />,
    );
    expect(screen.getByText('Envio parcial')).toBeInTheDocument();
    await userEvent.click(screen.getByText('Ver detalhes'));
    expect(screen.getByText('Destinos. Aceitos: 1. Com falha: 1. Ignorados: 1.')).toBeVisible();
    expect(screen.getByText(/Não confirma leitura ou chegada/)).toBeVisible();
    expect(screen.getByRole('link', { name: 'Revisar canais de envio' })).toHaveAttribute(
      'href',
      '/settings/delivery',
    );
  });

  it('distinguishes an interrupted transport from zero successful deliveries', async () => {
    renderWithProviders(
      <AlertEvaluationStatus
        evaluation={{
          status: 'failed',
          reason: 'transport',
          startedAt: '2026-09-09T12:00:00Z',
          finishedAt: '2026-09-09T12:01:00Z',
        }}
      />,
    );
    await userEvent.click(screen.getByText('Ver detalhes'));
    expect(screen.getByText(/pode ter sido parcial/)).toBeVisible();
    expect(screen.queryByText(/Destinos:/)).not.toBeInTheDocument();
  });

  it('does not present a missing finish timestamp as proof the worker is still running', async () => {
    renderWithProviders(
      <AlertEvaluationStatus
        evaluation={{ status: 'started', startedAt: '2026-09-09T12:00:00Z', finishedAt: null }}
      />,
    );
    expect(screen.getByText('Verificação iniciada, sem conclusão registrada')).toBeInTheDocument();
    await userEvent.click(screen.getByText('Ver detalhes'));
    expect(screen.getByText(/não confirma que a tarefa ainda está em execução/)).toBeVisible();
  });

  it('keeps unavailable evaluation separate from a condition that did not match', async () => {
    renderWithProviders(
      <AlertEvaluationStatus
        evaluation={{
          status: 'unavailable',
          reason: 'data_age_future',
          startedAt: '2026-09-09T12:00:00Z',
          finishedAt: '2026-09-09T12:01:00Z',
        }}
      />,
    );
    await userEvent.click(screen.getByText('Ver detalhes'));
    expect(screen.getByText(/A data mais recente está no futuro/)).toBeVisible();
    expect(screen.queryByText('Condição não atendida')).not.toBeInTheDocument();
  });
});
