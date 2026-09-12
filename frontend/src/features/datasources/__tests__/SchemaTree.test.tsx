/**
 * Schema explorer meta line: how fresh the introspection is. It reads as a
 * relative time ("sincronizado há 2 horas") and keeps the exact instant in the
 * title, and it must still work against a server that only sends the legacy
 * `introspectedAt` spelling.
 */
import { screen } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { SchemaTree } from '../components/SchemaTree';
import { renderWithProviders } from './test-utils';

const server = setupTestServer();

const ULID = '01J00000000000000000000001';
const SCHEMA = `*/api/v1/datasources/${ULID}/schema`;

/** Two hours before "now", so the relative phrasing is stable. */
const TWO_HOURS_AGO = new Date(Date.now() - 2 * 3_600_000).toISOString();

function schemaResponse(meta: Record<string, unknown>) {
  return HttpResponse.json({
    data: {
      tables: [{ name: 'orders', type: 'table', rowCount: 12, columns: [] }],
    },
    meta: { cached: false, tablesCount: 1, ...meta },
  });
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('SchemaTree meta line', () => {
  it('preserves table browsing without offering authoring insights in reader mode', async () => {
    server.use(http.get(SCHEMA, () => schemaResponse({ syncedAt: TWO_HOURS_AGO })));
    renderWithProviders(<SchemaTree ulid={ULID} allowInsights={false} />);
    expect(await screen.findByRole('button', { name: /orders/ })).toBeVisible();
    expect(screen.queryByRole('button', { name: /Analisar/ })).not.toBeInTheDocument();
  });
  it('renders how long ago the schema was synced, with the instant in the title', async () => {
    server.use(
      http.get(SCHEMA, () =>
        schemaResponse({ syncedAt: TWO_HOURS_AGO, introspectedAt: TWO_HOURS_AGO }),
      ),
    );

    renderWithProviders(<SchemaTree ulid={ULID} />);

    const line = await screen.findByText(/Esquema sincronizado há 2 horas/);
    expect(line).toBeInTheDocument();
    expect(line).toHaveAttribute('title', expect.stringContaining('/'));
  });

  it('marks a cache hit while still showing the relative time', async () => {
    server.use(
      http.get(SCHEMA, () =>
        schemaResponse({ cached: true, syncedAt: TWO_HOURS_AGO, introspectedAt: TWO_HOURS_AGO }),
      ),
    );

    renderWithProviders(<SchemaTree ulid={ULID} />);

    expect(
      await screen.findByText(/Esquema em cache · sincronizado há 2 horas/),
    ).toBeInTheDocument();
  });

  it('falls back to the legacy introspectedAt spelling', async () => {
    server.use(
      http.get(SCHEMA, () => schemaResponse({ syncedAt: null, introspectedAt: TWO_HOURS_AGO })),
    );

    renderWithProviders(<SchemaTree ulid={ULID} />);

    expect(await screen.findByText(/sincronizado há 2 horas/)).toBeInTheDocument();
  });

  it('omits the meta line when the server reports no sync timestamp', async () => {
    server.use(http.get(SCHEMA, () => schemaResponse({ syncedAt: null, introspectedAt: null })));

    renderWithProviders(<SchemaTree ulid={ULID} />);

    expect(await screen.findByText('orders')).toBeInTheDocument();
    expect(screen.queryByText(/sincronizado/)).not.toBeInTheDocument();
  });
});
