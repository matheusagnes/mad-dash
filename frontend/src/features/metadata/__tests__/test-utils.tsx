import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import type { MetadataColumnRow, MetadataColumnsPayload, MetadataTableRow } from '../types';

// jsdom ships neither; Radix expects both.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
Element.prototype.scrollIntoView ??= function scrollIntoView() {};

/** Fresh QueryClient (no retries — errors surface immediately) + MemoryRouter. */
export function renderWithProviders(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

/** GET /auth/me shape — the only endpoint that reports the caller's role. */
export function makeMembership(role: 'owner' | 'admin' | 'editor' | 'viewer' = 'admin') {
  return {
    user: { ulid: '01J0000000000000000000USR1', name: 'Ana', email: 'ana@example.com' },
    organizations: [
      {
        ulid: '01J0000000000000000000ORG1',
        name: 'Acme BI',
        slug: 'acme-bi',
        planCode: 'pro',
        createdAt: '2026-07-01T09:00:00Z',
        role,
        current: true,
      },
    ],
  };
}

export const CONNECTION = {
  ulid: '01J0000000000000000000DS01',
  name: 'Warehouse',
  engine: 'pgsql',
  mode: 'direct',
  status: 'online',
};

export function makeTableRow(overrides: Partial<MetadataTableRow> = {}): MetadataTableRow {
  return {
    name: 'orders',
    type: 'table',
    columnsCount: 4,
    rowEstimate: 1200,
    displayName: null,
    description: null,
    hidden: false,
    labelColumn: null,
    customizedColumns: 0,
    hiddenColumns: 0,
    ...overrides,
  };
}

export function makeColumn(overrides: Partial<MetadataColumnRow> = {}): MetadataColumnRow {
  const type = overrides.type ?? 'string';

  return {
    name: 'status',
    nativeType: 'varchar',
    type,
    isPrimary: false,
    isForeign: false,
    semanticTypeOptions:
      type === 'number'
        ? ['currency', 'percent', 'quantity']
        : type === 'string'
          ? ['country', 'url', 'email', 'identifier']
          : [],
    displayName: null,
    description: null,
    hidden: false,
    semanticType: null,
    formatOptions: null,
    fk: null,
    ...overrides,
  };
}

/** The four-column `orders` fixture every editor test works against. */
export function makeColumnsPayload(
  overrides: Partial<MetadataColumnsPayload> = {},
): MetadataColumnsPayload {
  return {
    table: {
      name: 'orders',
      type: 'table',
      columnsCount: 4,
      rowEstimate: 1200,
      displayName: null,
      description: null,
      hidden: false,
      labelColumn: null,
      internal: false,
      library: false,
      kind: null,
      owner: null,
    },
    columns: [
      makeColumn({ name: 'id', type: 'number', nativeType: 'bigint', isPrimary: true }),
      makeColumn({ name: 'customer_id', type: 'number', nativeType: 'bigint', isForeign: true }),
      makeColumn({ name: 'status', type: 'string', nativeType: 'varchar' }),
      makeColumn({ name: 'total_cents', type: 'number', nativeType: 'bigint' }),
    ],
    ...overrides,
  };
}
