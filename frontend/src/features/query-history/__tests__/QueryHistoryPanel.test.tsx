/**
 * The SQL editors' "Histórico" panel, now backed by the server.
 *
 * Two properties matter more than the rest and both are asserted here:
 *
 *  - a list row carries NO statement, so restoring one is a fetch of
 *    `/query-runs/{id}` — the test counts that request rather than assuming
 *    the text was already on screen;
 *  - runs recorded before this shipped still live in `md.sqlHistory`, and the
 *    migration is graceful: they are listed under their own heading and
 *    restore straight from sessionStorage.
 */
import { screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/usage/__tests__/test-utils';
import { pushSqlHistory, SQL_HISTORY_KEY } from '@/features/widgets/lib/sql-history';
import { setupTestServer } from '@/test/msw';
import { QueryHistoryPanel } from '../components/QueryHistoryPanel';
import { QueryRunDetailDialog } from '../components/QueryRunDetailDialog';
import type { QueryRun } from '../types';

const server = setupTestServer();

const RUNS = '*/api/v1/query-runs';

function makeRun(overrides: Partial<QueryRun> = {}): QueryRun {
  return {
    id: 42,
    source: 'preview',
    status: 'ok',
    rowCount: 7,
    execMs: 25,
    cacheHit: false,
    bindingsCount: 0,
    createdAt: '2026-08-17T12:00:00Z',
    errorCode: null,
    errorHint: null,
    dataSource: { ulid: 'ds1', name: 'Sales DB', engine: 'sqlite', deleted: false },
    user: { ulid: 'usr1', name: 'Ana' },
    widget: null,
    ...overrides,
  };
}

/** Stubs the list; returns the spy that saw every `source` filter. */
function listHandler(runs: QueryRun[] = [makeRun()]) {
  const seen = vi.fn();

  server.use(
    http.get(RUNS, ({ request }) => {
      const url = new URL(request.url);
      seen({ source: url.searchParams.get('source'), search: url.searchParams.get('search') });
      return HttpResponse.json({
        data: runs,
        meta: { page: 1, perPage: 20, total: runs.length },
      });
    }),
  );

  return seen;
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  globalThis.sessionStorage?.removeItem(SQL_HISTORY_KEY);
});

describe('QueryHistoryPanel', () => {
  it('explains restricted history and does not offer restore or insert', async () => {
    listHandler([makeRun({ detailsRestricted: true, rowCount: null, bindingsCount: null })]);
    const restore = vi.fn();
    renderWithProviders(<QueryHistoryPanel onRestore={restore} onInsert={vi.fn()} dirty={false} />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Histórico' }));
    expect(await screen.findByRole('status')).toHaveTextContent('regras atuais de acesso');
    expect(screen.getByText('Sales DB').closest('button')).toBeDisabled();
    expect(screen.getByRole('button', { name: /Inserir/ })).toBeDisabled();
    expect(screen.queryByText('0 linhas')).not.toBeInTheDocument();
    expect(restore).not.toHaveBeenCalled();
  });

  it('revalidates a reopened detail and never displays its old statement during refresh', async () => {
    let reads = 0;
    let release: () => void = () => {};
    const blocked = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get('*/api/v1/query-runs/42', async () => {
        reads++;
        if (reads > 1) await blocked;
        return HttpResponse.json({
          data: {
            ...makeRun({ detailsRestricted: reads > 1, rowCount: reads > 1 ? null : 7 }),
            statement: reads > 1 ? null : 'SELECT previously_allowed',
            error: null,
            dashboardId: null,
            datasetId: null,
            embedded: false,
          },
        });
      }),
    );
    function History() {
      const [id, setId] = useState<number | null>(42);
      return (
        <>
          <button onClick={() => setId(42)}>Abrir detalhe</button>
          <QueryRunDetailDialog runId={id} onClose={() => setId(null)} />
        </>
      );
    }
    renderWithProviders(<History />);
    const user = userEvent.setup();
    await screen.findByText('SELECT previously_allowed');
    await user.keyboard('{Escape}');
    await user.click(screen.getByRole('button', { name: 'Abrir detalhe' }));
    await waitFor(() => expect(reads).toBe(2));
    expect(screen.queryByText('SELECT previously_allowed')).not.toBeInTheDocument();
    release();
    expect(await screen.findByRole('status')).toHaveTextContent('regras atuais de acesso');
    expect(screen.queryByText('SELECT previously_allowed')).not.toBeInTheDocument();
  });
  it('lists the server history and fetches the statement only when a row is picked', async () => {
    const seen = listHandler();
    const detail = vi.fn();

    server.use(
      http.get('*/api/v1/query-runs/:id', ({ params }) => {
        detail(params.id);
        return HttpResponse.json({
          data: { ...makeRun(), statement: 'SELECT 1 AS one', error: null },
        });
      }),
    );

    const onRestore = vi.fn();
    renderWithProviders(<QueryHistoryPanel onRestore={onRestore} dirty={false} />);
    const user = userEvent.setup();

    // Nothing is requested until the panel opens.
    expect(seen).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: 'Histórico' }));

    // Editor runs only — a dashboard render is not "a query I ran".
    await waitFor(() =>
      expect(seen).toHaveBeenCalledWith(expect.objectContaining({ source: 'preview' })),
    );
    expect(await screen.findByText('Sales DB')).toBeInTheDocument();
    expect(screen.getByText('7 linhas')).toBeInTheDocument();

    // The row shows no SQL at all: the list response never carries it.
    expect(screen.queryByText(/SELECT/)).not.toBeInTheDocument();
    expect(detail).not.toHaveBeenCalled();

    await user.click(screen.getByText('Sales DB'));

    await waitFor(() => expect(detail).toHaveBeenCalledWith('42'));
    await waitFor(() => expect(onRestore).toHaveBeenCalledWith('SELECT 1 AS one'));
  });

  it('confirms before replacing unsaved editor content', async () => {
    listHandler();
    server.use(
      http.get('*/api/v1/query-runs/:id', () =>
        HttpResponse.json({ data: { ...makeRun(), statement: 'SELECT 2', error: null } }),
      ),
    );

    const onRestore = vi.fn();
    renderWithProviders(<QueryHistoryPanel onRestore={onRestore} dirty />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: 'Histórico' }));
    await user.click(await screen.findByText('Sales DB'));

    expect(await screen.findByText('Substituir o SQL do editor?')).toBeInTheDocument();
    expect(onRestore).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: 'Restaurar' }));
    await waitFor(() => expect(onRestore).toHaveBeenCalledWith('SELECT 2'));
  });

  it('marks a failed run instead of showing the driver message', async () => {
    listHandler([
      makeRun({
        status: 'error',
        rowCount: null,
        errorCode: 'query.failed',
        errorHint: 'syntax_error',
      }),
    ]);

    renderWithProviders(<QueryHistoryPanel onRestore={vi.fn()} dirty={false} />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: 'Histórico' }));

    expect(await screen.findByText('Falhou')).toBeInTheDocument();
  });

  it('still offers the queries this browser saved before the server history existed', async () => {
    listHandler([]);
    pushSqlHistory({ sql: 'SELECT legacy', datasourceUlid: 'ds1', rowCount: 3 });

    const onRestore = vi.fn();
    renderWithProviders(<QueryHistoryPanel onRestore={onRestore} dirty={false} />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: 'Histórico' }));

    expect(await screen.findByText('Salvas só neste navegador')).toBeInTheDocument();

    // A local entry carries its own text, so it restores without a round trip.
    await user.click(screen.getByText('SELECT legacy'));
    expect(onRestore).toHaveBeenCalledWith('SELECT legacy');
  });

  it('clears the local group without touching the server history', async () => {
    listHandler([makeRun()]);
    pushSqlHistory({ sql: 'SELECT legacy', datasourceUlid: 'ds1', rowCount: 3 });

    renderWithProviders(<QueryHistoryPanel onRestore={vi.fn()} dirty={false} />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: 'Histórico' }));
    await user.click(await screen.findByRole('button', { name: 'Limpar histórico local' }));

    await waitFor(() => expect(screen.queryByText('SELECT legacy')).not.toBeInTheDocument());
    expect(screen.getByText('Sales DB')).toBeInTheDocument();
  });

  it('reports an empty history', async () => {
    listHandler([]);

    renderWithProviders(<QueryHistoryPanel onRestore={vi.fn()} dirty={false} />);
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: 'Histórico' }));

    expect(await screen.findByText('Nenhuma consulta executada ainda.')).toBeInTheDocument();
  });
});
