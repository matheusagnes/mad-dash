/**
 * /browse — the four states that decide whether a new user gets anywhere
 * (loading, error, no connection at all, cold cache) and the search behaviour
 * on top of them.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { membership } from '@/test/membership';
import { BrowsePage } from '../pages/BrowsePage';
import { makeDataSource, makeTableRow, renderWithProviders } from './test-utils';

const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership() })),
);

const SOURCES = '*/api/v1/browse/datasources';
const TABLES = '*/api/v1/browse/tables';
const SYNC = '*/api/v1/browse/datasources/:ulid/sync';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('BrowsePage', () => {
  it('shows a skeleton while the connections load', () => {
    server.use(
      http.get(SOURCES, () => HttpResponse.json({ data: [] })),
      http.get(TABLES, () =>
        HttpResponse.json({ data: [], meta: { page: 1, perPage: 30, total: 0 } }),
      ),
    );

    renderWithProviders(<BrowsePage />);

    expect(screen.getByTestId('browse-loading')).toBeInTheDocument();
  });

  it('offers a retry when the connection list fails', async () => {
    server.use(
      http.get(SOURCES, () =>
        HttpResponse.json({ error: { code: 'internal.error', message: 'boom' } }, { status: 500 }),
      ),
      http.get(TABLES, () =>
        HttpResponse.json({ data: [], meta: { page: 1, perPage: 30, total: 0 } }),
      ),
    );

    renderWithProviders(<BrowsePage />);

    expect(await screen.findByText('Não foi possível carregar suas conexões')).toBeInTheDocument();
  });

  it('points a workspace with no connection at the place that fixes it', async () => {
    server.use(
      http.get(SOURCES, () => HttpResponse.json({ data: [] })),
      http.get(TABLES, () =>
        HttpResponse.json({ data: [], meta: { page: 1, perPage: 30, total: 0 } }),
      ),
    );

    renderWithProviders(<BrowsePage />);

    expect(await screen.findByText('Nenhuma conexão ainda')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Conectar um banco' })).toHaveAttribute(
      'href',
      '/connections/new',
    );
  });

  it('says the catalog is not synced yet for a cold cache, and syncs on demand', async () => {
    let synced = false;

    server.use(
      http.get(SOURCES, () =>
        HttpResponse.json({
          data: [makeDataSource({ cold: !synced, tablesCount: synced ? 3 : 0 })],
        }),
      ),
      http.get(TABLES, () =>
        HttpResponse.json({
          data: synced ? [makeTableRow()] : [],
          meta: { page: 1, perPage: 30, total: synced ? 1 : 0 },
        }),
      ),
      http.post(SYNC, () => {
        synced = true;
        return HttpResponse.json({ data: makeDataSource({ cold: false, tablesCount: 3 }) });
      }),
    );

    renderWithProviders(<BrowsePage />);

    // Honest: nothing is running, so it must not claim to be syncing.
    expect(await screen.findByText('Catálogo ainda não sincronizado')).toBeInTheDocument();
    expect(screen.queryByText('Lendo a estrutura da conexão…')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: /Sincronizar agora/ }));

    expect(await screen.findByText('orders')).toBeInTheDocument();
  });

  it('lists the tables and asks the user to pick one', async () => {
    server.use(
      http.get(SOURCES, () => HttpResponse.json({ data: [makeDataSource()] })),
      http.get(TABLES, () =>
        HttpResponse.json({
          data: [makeTableRow(), makeTableRow({ name: 'customers' })],
          meta: { page: 1, perPage: 30, total: 2 },
        }),
      ),
    );

    renderWithProviders(<BrowsePage />);

    expect(await screen.findByText('orders')).toBeInTheDocument();
    expect(screen.getByText('customers')).toBeInTheDocument();
    expect(screen.getByText('Escolha uma tabela')).toBeInTheDocument();
  });

  it('debounces the search, sends the term and reports which column matched', async () => {
    const seen: string[] = [];

    server.use(
      http.get(SOURCES, () => HttpResponse.json({ data: [makeDataSource()] })),
      http.get(TABLES, ({ request }) => {
        const q = new URL(request.url).searchParams.get('q');
        if (q) seen.push(q);

        return HttpResponse.json({
          data:
            q === 'pais'
              ? [makeTableRow({ name: 'customers', matchedColumns: ['pais'] })]
              : [makeTableRow()],
          meta: { page: 1, perPage: 30, total: 1 },
        });
      }),
    );

    renderWithProviders(<BrowsePage />);
    await screen.findByText('orders');

    await userEvent.type(screen.getByPlaceholderText('Buscar tabela ou coluna…'), 'pais');

    expect(await screen.findByText('Colunas: pais')).toBeInTheDocument();
    // Debounced: the four keystrokes produced a single request.
    await waitFor(() => expect(seen).toEqual(['pais']));
  });

  it('does not search below the minimum term length', async () => {
    const seen: (string | null)[] = [];

    server.use(
      http.get(SOURCES, () => HttpResponse.json({ data: [makeDataSource()] })),
      http.get(TABLES, ({ request }) => {
        seen.push(new URL(request.url).searchParams.get('q'));

        return HttpResponse.json({
          data: [makeTableRow()],
          meta: { page: 1, perPage: 30, total: 1 },
        });
      }),
    );

    renderWithProviders(<BrowsePage />);
    await screen.findByText('orders');

    await userEvent.type(screen.getByPlaceholderText('Buscar tabela ou coluna…'), 'p');

    await waitFor(() => expect(seen).toEqual([null]));
  });

  it('says so when a search matches nothing', async () => {
    server.use(
      http.get(SOURCES, () => HttpResponse.json({ data: [makeDataSource()] })),
      http.get(TABLES, ({ request }) =>
        HttpResponse.json({
          data: new URL(request.url).searchParams.get('q') ? [] : [makeTableRow()],
          meta: { page: 1, perPage: 30, total: 0 },
        }),
      ),
    );

    renderWithProviders(<BrowsePage />);
    await screen.findByText('orders');

    await userEvent.type(screen.getByPlaceholderText('Buscar tabela ou coluna…'), 'zzz');

    expect(await screen.findByText('Nenhuma tabela ou coluna com esse nome.')).toBeInTheDocument();
  });
});
