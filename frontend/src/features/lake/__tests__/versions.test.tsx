import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { CopyAgain } from '../components/CopyAgain';
import { Runs } from '../components/Runs';
import type { LakeRun, LakeTable } from '../types';
import { makeRun, makeTable } from './fixtures';

const server = setupTestServer();
const show = (page: ReactNode) =>
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter>{page}</MemoryRouter>
    </QueryClientProvider>,
  );

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('the versions of a table', () => {
  const runs = (list: LakeRun[], table: Partial<LakeTable> = {}) => {
    const asked: string[] = [];
    server.use(
      http.get('*/api/v1/lake/tables/:ulid/runs', () =>
        HttpResponse.json({ data: list, meta: { total: list.length } }),
      ),
      http.post('*/api/v1/lake/tables/:ulid/runs/:run/back', ({ params }) => {
        asked.push(String(params.run));
        return HttpResponse.json({ data: makeTable() });
      }),
    );
    show(<Runs table={makeTable(table)} />);
    return asked;
  };

  it('goes back only to the ones that are there, and after saying what happens', async () => {
    const asked = runs([makeRun(), makeRun({ ulid: 'OLD', kind: 'whole', back: true })]);
    const button = await screen.findByRole('button', { name: /Voltar à versão de/ });
    await userEvent.click(button);
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent('50.000 linhas');
    expect(dialog).toHaveTextContent('A agenda para até você pedir uma cópia');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Voltar a esta versão' }));
    await waitFor(() => expect(asked).toEqual(['OLD']));
  });

  it('waits for the copy that is going on', async () => {
    runs([makeRun({ back: true })], { state: 'running' });
    expect(await screen.findByRole('button', { name: /Voltar à versão de/ })).toBeDisabled();
  });

  it('says which version a table went back to, and which days were read', async () => {
    runs([
      makeRun({ kind: 'back', from: '2026-12-24T09:00:00Z' }),
      makeRun({
        ulid: 'DAYS',
        kind: 'period',
        period: { column: 'pago_em', from: '2026-12-01', to: '2026-12-03' },
      }),
    ]);
    expect(await screen.findByText(/da cópia de 24\/12\/2026/)).toBeVisible();
    expect(screen.getByText('só um período, pela coluna pago_em')).toBeVisible();
  });
});

describe('copying again', () => {
  const again = (table: Partial<LakeTable> = {}) => {
    const asked: unknown[] = [];
    const closed = vi.fn();
    server.use(
      http.get('*/api/v1/lake/tables/:ulid/period', () =>
        HttpResponse.json({ data: { rows: 1234 } }),
      ),
      http.post('*/api/v1/lake/tables/:ulid/runs', async ({ request }) => {
        asked.push(await request.json());
        return HttpResponse.json({ data: makeTable() });
      }),
    );
    show(<CopyAgain table={makeTable(table)} onClose={closed} />);
    return { asked, closed };
  };

  it('reads some days, and says how many rows of them there are', async () => {
    const { asked, closed } = again();
    const from = screen.getByLabelText('Do dia');
    await userEvent.clear(from);
    await userEvent.type(from, '2026-12-01');
    expect(await screen.findByText(/este período tem hoje: 1.234 linhas/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Copiar de novo' }));
    await waitFor(() => expect(closed).toHaveBeenCalled());
    expect(asked).toEqual([
      { period: expect.objectContaining({ column: 'updated_at', from: '2026-12-01' }) as unknown },
    ]);
  });

  it('ends in the day that it is where the organization is', async () => {
    server.use(
      http.get('*/api/v1/organizations/current', () =>
        HttpResponse.json({ data: { timezone: 'America/Sao_Paulo' } }),
      ),
    );
    vi.useFakeTimers({ now: new Date('2026-12-27T01:00:00Z'), toFake: ['Date'] });
    try {
      again();
      await waitFor(() => expect(screen.getByLabelText('Ao dia')).toHaveValue('2026-12-26'));
      expect(screen.getByLabelText('Do dia')).toHaveValue('2026-12-19');
    } finally {
      vi.useRealTimers();
    }
  });

  it('reads all of it when no column has a date', async () => {
    const { asked } = again({ columns: [] });
    expect(screen.getByRole('radio', { name: 'Só alguns dias' })).toBeDisabled();
    await userEvent.click(screen.getByRole('button', { name: 'Copiar de novo' }));
    await waitFor(() => expect(asked).toEqual([{ whole: true }]));
  });
});
