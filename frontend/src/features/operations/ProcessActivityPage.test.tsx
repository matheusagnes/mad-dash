import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeEach, afterEach, it, expect, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ProcessActivityPage } from './ProcessActivityPage';

const data = {
  recovery: {
    state: 'not_configured',
    createdAt: null,
    checkedAt: null,
    maxAgeHours: 48,
    drill: { state: 'unknown', finishedAt: null, maxAgeHours: 720 },
  },
  observedAt: '2026-09-09T12:00:00+00:00',
  scheduler: { state: 'recent', lastSeenAt: '2026-09-09T11:59:00+00:00', thresholdSeconds: 300 },
  workersRequired: true,
  workers: [
    {
      queue: 'reports',
      state: 'stale',
      lastSeenAt: '2026-09-09T11:40:00+00:00',
      thresholdSeconds: 600,
    },
  ],
  tasks: [
    {
      command: 'mad-dash:check-alerts',
      nextAt: '2026-09-09T12:01:00+00:00',
      lastAt: '2026-09-09T11:59:00+00:00',
      tookMs: 40,
      failed: true,
    },
  ],
  failedJobs: [{ job: 'export.write', queue: 'reports', failedAt: '2026-09-09T11:40:00+00:00' }],
};
const response = () => Response.json({ data });
const show = () =>
  render(
    <MemoryRouter>
      <ProcessActivityPage />
    </MemoryRouter>,
  );
async function connect(key = 'isolated-test-key') {
  if (key) await userEvent.type(screen.getByLabelText('Chave de métricas'), key);
  await userEvent.click(screen.getByRole('button', { name: 'Consultar processos' }));
}
beforeEach(async () => {
  await i18n.changeLanguage('pt-BR');
});
afterEach(() => vi.restoreAllMocks());

it('uses an installation key without cookies or persistent storage and labels activity as a snapshot', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response());
  const storage = vi.spyOn(Storage.prototype, 'setItem');
  show();
  expect(fetch).not.toHaveBeenCalled();
  await connect();
  expect(await screen.findByText('Atividade recente')).toBeVisible();
  expect(screen.getByText('Sinal atrasado')).toBeVisible();
  expect(screen.getByRole('status')).toHaveTextContent('Retrato consultado');
  expect(fetch).toHaveBeenCalledWith(
    '/api/v1/metrics/processes',
    expect.objectContaining({
      credentials: 'omit',
      cache: 'no-store',
      redirect: 'error',
      headers: { Authorization: 'Bearer isolated-test-key' },
    }),
  );
  expect(screen.getByLabelText('Chave de métricas')).toHaveValue('');
  expect(storage).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole('button', { name: 'Atualizar' }));
  await screen.findByText('Atividade recente');
  expect(fetch.mock.lastCall?.[1]?.headers).toEqual({ Authorization: 'Bearer isolated-test-key' });
  await userEvent.click(screen.getByRole('button', { name: 'Limpar acesso e resultados' }));
  expect(screen.queryByRole('article')).not.toBeInTheDocument();
  expect(screen.getByLabelText('Chave de métricas')).toHaveFocus();
  await connect('');
  expect(fetch.mock.lastCall?.[1]?.headers).toEqual({});
});

it('removes previous results and the credential after revocation, and accepts a new key', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response());
  show();
  await connect();
  await screen.findByText('Atividade recente');
  fetch.mockResolvedValue(Response.json({}, { status: 401 }));
  await userEvent.click(screen.getByRole('button', { name: 'Atualizar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Acesso não autorizado');
  expect(screen.queryByText('Worker · reports')).not.toBeInTheDocument();
  fetch.mockImplementation(async () => response());
  await connect('replacement-key');
  await screen.findByText('Atividade recente');
  expect(fetch.mock.lastCall?.[1]?.headers).toEqual({ Authorization: 'Bearer replacement-key' });
});

it('ignores a late response after clearing, aborts the request and returns focus', async () => {
  let finish!: (response: Response) => void;
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  show();
  await connect();
  const signal = fetch.mock.lastCall?.[1]?.signal;
  await userEvent.click(screen.getByRole('button', { name: 'Limpar acesso e resultados' }));
  expect(signal?.aborted).toBe(true);
  expect(screen.getByLabelText('Chave de métricas')).toHaveFocus();
  await act(async () => finish(response()));
  expect(screen.queryByRole('article')).not.toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

it('aborts a pending request when leaving the page', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(
    (_url, options) =>
      new Promise((_resolve, reject) => {
        options?.signal?.addEventListener('abort', () =>
          reject(new DOMException('Aborted', 'AbortError')),
        );
      }),
  );
  const view = show();
  await connect();
  view.unmount();
  expect(fetch.mock.lastCall?.[1]?.signal?.aborted).toBe(true);
});

it('explains disabled metrics and rejects an invalid success payload', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockResolvedValue(Response.json({}, { status: 404 }));
  show();
  await connect();
  expect(await screen.findByRole('alert')).toHaveTextContent('MD_METRICS_ENABLED');
  fetch.mockResolvedValue(Response.json({ data: { scheduler: { state: 'healthy' } } }));
  await connect();
  await waitFor(() =>
    expect(screen.getByRole('alert')).toHaveTextContent('Não foi possível consultar'),
  );
  expect(screen.queryByRole('article')).not.toBeInTheDocument();
});

it('does not claim worker health for synchronous execution', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    Response.json({ data: { ...data, workersRequired: false, workers: [] } }),
  );
  show();
  await connect();
  expect(await screen.findByText(/não há worker separado/)).toBeVisible();
  expect(screen.getAllByRole('article')).toHaveLength(3);
});
