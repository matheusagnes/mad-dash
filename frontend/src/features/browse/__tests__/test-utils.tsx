import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import type { BrowseDataSource, BrowseTableRow, TablePreview, TableProfile } from '../types';

// jsdom ships neither of these; Radix expects both.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
Element.prototype.scrollIntoView ??= function scrollIntoView() {};

/** Fresh QueryClient (no retries — errors surface immediately) + MemoryRouter. */
export function renderWithProviders(ui: ReactElement, { route = '/browse' }: { route?: string } = {}) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[route]}>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

export function makeDataSource(overrides: Partial<BrowseDataSource> = {}): BrowseDataSource {
  return {
    ulid: '01J0000000000000000000DS01',
    name: 'Vendas (Postgres)',
    engine: 'pgsql',
    status: 'online',
    tablesCount: 12,
    syncedAt: '2026-08-18T09:00:00Z',
    cold: false,
    ...overrides,
  };
}

export function makeTableRow(overrides: Partial<BrowseTableRow> = {}): BrowseTableRow {
  return {
    dataSource: { ulid: '01J0000000000000000000DS01', name: 'Vendas (Postgres)', engine: 'pgsql' },
    schema: 'vendas',
    name: 'orders',
    type: 'table',
    rowEstimate: 1204,
    columnsCount: 5,
    syncedAt: '2026-08-18T09:00:00Z',
    matchedColumns: [],
    ...overrides,
  };
}

export function makePreview(overrides: Partial<TablePreview> = {}): TablePreview {
  return {
    table: makeTableRow(),
    columns: [
      { name: 'id', type: 'number' },
      { name: 'status', type: 'string' },
    ],
    rows: [
      [1, 'paid'],
      [2, 'pending'],
    ],
    meta: {
      rowCount: 2,
      limit: 50,
      truncated: false,
      truncatedCells: false,
      execMs: 4,
      rowEstimate: 1204,
      estimated: true,
    },
    ...overrides,
  };
}

export function makeProfile(overrides: Partial<TableProfile> = {}): TableProfile {
  return {
    status: 'ok',
    columns: [
      {
        name: 'status',
        type: 'string',
        nativeType: 'TEXT',
        sampledRows: 100,
        nonNull: 90,
        nullPercent: 10,
        distinctCount: 3,
        min: null,
        max: null,
      },
    ],
    meta: { sampled: true, sampleRows: 5000, profiledColumns: 1, columnsCount: 5, cache: 'miss' },
    ...overrides,
  };
}
