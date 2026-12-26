/**
 * Settings › Metadados de tabelas.
 *
 * What these tests pin down is what the screen is FOR:
 *  - a non-admin never sees it at all;
 *  - renaming and hiding travel in ONE request, only for what changed;
 *  - the bulk actions ("hide every `*_id`", "set a semantic type on the
 *    selection") really touch the whole selection, and silently skip columns
 *    whose storage type cannot take the intent instead of failing the batch;
 *  - the live preview shows the effect BEFORE saving;
 *  - "restaurar padrão" clears a column back to its physical defaults.
 */
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { MetadataPanel } from '../components/MetadataPanel';
import type { MetadataColumnsPayload, MetadataTableRow } from '../types';
import {
  CONNECTION,
  makeColumn,
  makeColumnsPayload,
  makeMembership,
  makeTableRow,
  renderWithProviders,
} from './test-utils';

const server = setupTestServer();

const ME = '*/api/v1/auth/me';
const CONNECTIONS = '*/api/v1/datasources';
const TABLES = '*/api/v1/metadata/datasources/:ulid/tables';
const COLUMNS = '*/api/v1/metadata/datasources/:ulid/columns';
const ORPHANS = '*/api/v1/metadata/datasources/:ulid/orphans';
const UPDATE = '*/api/v1/metadata/datasources/:ulid';

interface Options {
  role?: 'admin' | 'editor';
  tables?: MetadataTableRow[];
  columns?: MetadataColumnsPayload;
  orphans?: { tables: unknown[]; columns: unknown[] };
  onUpdate?: (body: unknown) => void;
}

function handlers({
  role = 'admin',
  tables = [makeTableRow()],
  columns = makeColumnsPayload(),
  orphans = { tables: [], columns: [] },
  onUpdate,
}: Options = {}) {
  server.use(
    http.get(ME, () => HttpResponse.json({ data: makeMembership(role) })),
    http.get(CONNECTIONS, () => HttpResponse.json({ data: [CONNECTION] })),
    http.get(TABLES, () =>
      HttpResponse.json({
        data: tables,
        meta: { page: 1, perPage: 50, total: tables.length },
      }),
    ),
    http.get(COLUMNS, () => HttpResponse.json({ data: columns })),
    http.get(ORPHANS, () =>
      HttpResponse.json({
        data: orphans,
        meta: { tables: orphans.tables.length, columns: orphans.columns.length },
      }),
    ),
    http.put(UPDATE, async ({ request }) => {
      const body = await request.json();
      onUpdate?.(body);

      return HttpResponse.json({ data: { table: null, columns: [] } });
    }),
  );
}

/** Opens the panel on the `orders` table and waits for the column grid. */
async function openTable(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: /orders/i }));
  expect(await screen.findByLabelText('Nome exibido de status')).toBeInTheDocument();
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('MetadataPanel', () => {
  it('renders nothing at all for a non-admin', async () => {
    handlers({ role: 'editor' });

    const { container } = renderWithProviders(<MetadataPanel />);

    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });

  it('says out loud that the whole feature is advisory', async () => {
    handlers();

    renderWithProviders(<MetadataPanel />);

    expect(
      await screen.findByText(/Nenhuma análise já salva passa a responder outra coisa/),
    ).toBeInTheDocument();
  });

  it('sends only what changed, in one request', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | undefined;
    handlers({ onUpdate: (payload) => (body = payload as Record<string, unknown>) });

    renderWithProviders(<MetadataPanel />);
    await openTable(user);

    await user.type(await screen.findByLabelText('Nome exibido de status'), 'Situação');
    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));

    await waitFor(() => expect(body).toBeDefined());
    expect(body).toMatchObject({ table: 'orders' });
    // Untouched columns stay out of the payload entirely.
    expect(body?.columns).toHaveLength(1);
    expect((body?.columns as Array<Record<string, unknown>>)[0]).toMatchObject({
      column: 'status',
      displayName: 'Situação',
      hidden: false,
    });
    // The table row was not touched, so no attributes ride along.
    expect(body).not.toHaveProperty('attributes');
  });

  it('hides every id-shaped column with one bulk action', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | undefined;
    handlers({ onUpdate: (payload) => (body = payload as Record<string, unknown>) });

    renderWithProviders(<MetadataPanel />);
    await openTable(user);

    await user.click(screen.getByRole('button', { name: 'Ocultar colunas *_id' }));
    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));

    await waitFor(() => expect(body).toBeDefined());
    const patches = body?.columns as Array<Record<string, unknown>>;

    expect(patches.map((patch) => patch.column).sort()).toEqual(['customer_id', 'id']);
    expect(patches.every((patch) => patch.hidden === true)).toBe(true);
  });

  it('applies a semantic type to the selection and skips incompatible columns', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | undefined;
    handlers({ onUpdate: (payload) => (body = payload as Record<string, unknown>) });

    renderWithProviders(<MetadataPanel />);
    await openTable(user);

    // A numeric column and a textual one — `currency` only pairs with the first.
    await user.click(screen.getByLabelText('Selecionar total_cents'));
    await user.click(screen.getByLabelText('Selecionar status'));

    await user.selectOptions(screen.getByLabelText('Tipo semântico para a seleção'), 'currency');
    await user.click(screen.getByRole('button', { name: 'Aplicar' }));

    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));

    await waitFor(() => expect(body).toBeDefined());
    const patches = body?.columns as Array<Record<string, unknown>>;

    expect(patches).toHaveLength(1);
    expect(patches[0]).toMatchObject({
      column: 'total_cents',
      semanticType: 'currency',
      formatOptions: { currency: 'BRL' },
    });
  });

  it('previews the effect before anything is saved', async () => {
    const user = userEvent.setup();
    handlers();

    renderWithProviders(<MetadataPanel />);
    await openTable(user);

    const preview = () => screen.getByTestId('metadata-preview');
    expect(within(preview()).getByText('status')).toBeInTheDocument();

    await user.type(await screen.findByLabelText('Nome exibido de status'), 'Situação');

    // The badge follows the draft, with no request in between.
    expect(within(preview()).getByText('Situação')).toBeInTheDocument();
    expect(within(preview()).queryByText('status')).not.toBeInTheDocument();
  });

  it('turns off the date that was found in the values of a text', async () => {
    const user = userEvent.setup();
    let body: { columns: unknown[] } | undefined;
    handlers({
      columns: makeColumnsPayload({
        columns: [makeColumn({ name: 'seen_on', found: { type: 'date', read: 'iso' } })],
      }),
      onUpdate: (payload) => (body = payload as { columns: unknown[] }),
    });

    renderWithProviders(<MetadataPanel />);
    await user.click(await screen.findByRole('button', { name: /orders/i }));
    await user.click(await screen.findByLabelText('Mais opções de seen_on'));
    const reading = screen.getByLabelText('Ler seen_on como');
    expect(reading).toHaveDisplayValue('data (encontrado nos valores)');
    await user.selectOptions(reading, 'texto');
    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));
    await waitFor(() => expect(body).toBeDefined());
    expect(body?.columns).toMatchObject([
      { column: 'seen_on', readAs: { type: 'string', read: '' } },
    ]);
  });

  it('restores a column to its physical defaults', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | undefined;
    handlers({
      columns: makeColumnsPayload({
        columns: [
          makeColumn({
            name: 'total_cents',
            type: 'number',
            nativeType: 'bigint',
            displayName: 'Valor total',
            semanticType: 'currency',
            formatOptions: { currency: 'BRL' },
            hidden: true,
          }),
        ],
      }),
      onUpdate: (payload) => (body = payload as Record<string, unknown>),
    });

    renderWithProviders(<MetadataPanel />);
    await user.click(await screen.findByRole('button', { name: /orders/i }));

    const input = await screen.findByLabelText('Nome exibido de total_cents');
    expect(input).toHaveValue('Valor total');

    await user.click(screen.getByLabelText('Restaurar padrão de total_cents'));
    expect(input).toHaveValue('');

    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));

    await waitFor(() => expect(body).toBeDefined());
    // Every override is explicitly cleared — the server deletes the row.
    expect((body?.columns as Array<Record<string, unknown>>)[0]).toMatchObject({
      column: 'total_cents',
      displayName: null,
      semanticType: null,
      formatOptions: null,
      fk: null,
      hidden: false,
    });
  });

  it('offers to clean up metadata whose column vanished', async () => {
    const user = userEvent.setup();
    let pruned = false;
    handlers({
      orphans: {
        tables: [],
        columns: [
          { table: 'orders', column: 'legacy_flag', displayName: 'Antigo', orphanedAt: null },
        ],
      },
    });
    server.use(
      http.delete(ORPHANS, () => {
        pruned = true;

        return HttpResponse.json({ data: { tables: 0, columns: 1 } });
      }),
    );

    renderWithProviders(<MetadataPanel />);

    expect(await screen.findByText(/coluna orders.legacy_flag/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Limpar órfãos' }));

    await waitFor(() => expect(pruned).toBe(true));
  });

  it('sends the table-level patch when only the table changed', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | undefined;
    handlers({ onUpdate: (payload) => (body = payload as Record<string, unknown>) });

    renderWithProviders(<MetadataPanel />);
    await openTable(user);

    await user.type(screen.getByLabelText('Nome exibido da tabela'), 'Pedidos');
    await user.click(screen.getByLabelText('Ocultar esta tabela'));
    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));

    await waitFor(() => expect(body).toBeDefined());
    expect(body?.attributes).toMatchObject({ displayName: 'Pedidos', hidden: true });
    expect(body?.columns).toHaveLength(0);
  });
});
