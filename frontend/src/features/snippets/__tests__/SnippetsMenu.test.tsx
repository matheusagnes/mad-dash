/**
 * The Snippets dropdown of the SQL editor toolbars (MSW-backed):
 * - the library is only fetched once the panel opens;
 * - clicking a row INSERTS its body at the caret (it never replaces the query)
 *   and closes the panel;
 * - the search box filters in the browser;
 * - "Salvar seleção como snippet" is disabled without an editor selection, and
 *   with one it opens the dialog seeded from that selection and POSTs it.
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { SnippetsMenu } from '../components/SnippetsMenu';
import type { SqlSnippet } from '../types';

// jsdom has no ResizeObserver; Radix Popover/Dialog expect one.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

const SNIPPETS: SqlSnippet[] = [
  {
    ulid: '01jz0000000000000000000001',
    name: 'Últimos 30 dias',
    description: 'Recorte padrão de período',
    sql: "WHERE o.created_at >= date('now', '-30 day')",
    params: [],
  },
  {
    ulid: '01jz0000000000000000000002',
    name: 'Join de pedidos',
    description: null,
    sql: 'JOIN customers c ON c.id = o.customer_id',
    params: [],
  },
];

const server = setupTestServer();

function renderMenu({ selection = '' }: { selection?: string } = {}) {
  const onInsert = vi.fn();
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  render(
    <QueryClientProvider client={queryClient}>
      <SnippetsMenu onInsert={onInsert} getSelection={() => selection} />
    </QueryClientProvider>,
  );

  return { onInsert };
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  server.use(http.get('*/api/v1/snippets', () => HttpResponse.json({ data: SNIPPETS })));
});

describe('SnippetsMenu — listing', () => {
  it('fetches nothing until the panel is opened', async () => {
    const user = userEvent.setup();
    let calls = 0;
    server.use(
      http.get('*/api/v1/snippets', () => {
        calls += 1;
        return HttpResponse.json({ data: SNIPPETS });
      }),
    );

    renderMenu();
    expect(calls).toBe(0);

    await user.click(screen.getByRole('button', { name: 'Snippets' }));
    await screen.findByText('Últimos 30 dias');
    expect(calls).toBe(1);
  });

  it('filters the library in the browser', async () => {
    const user = userEvent.setup();
    renderMenu();

    await user.click(screen.getByRole('button', { name: 'Snippets' }));
    await screen.findByText('Últimos 30 dias');

    await user.type(screen.getByLabelText('Buscar snippets…'), 'join');

    expect(screen.getByText('Join de pedidos')).toBeInTheDocument();
    expect(screen.queryByText('Últimos 30 dias')).not.toBeInTheDocument();

    // …and reports when nothing matches, distinctly from an empty library.
    await user.clear(screen.getByLabelText('Buscar snippets…'));
    await user.type(screen.getByLabelText('Buscar snippets…'), 'zzz');
    expect(screen.getByText('Nenhum snippet corresponde à busca.')).toBeInTheDocument();
  });

  it('reports an empty library', async () => {
    const user = userEvent.setup();
    server.use(http.get('*/api/v1/snippets', () => HttpResponse.json({ data: [] })));

    renderMenu();
    await user.click(screen.getByRole('button', { name: 'Snippets' }));

    expect(await screen.findByText('Nenhum snippet salvo ainda.')).toBeInTheDocument();
  });
});

describe('SnippetsMenu — insert at cursor', () => {
  it('hands the body to the editor and closes the panel', async () => {
    const user = userEvent.setup();
    const { onInsert } = renderMenu();

    await user.click(screen.getByRole('button', { name: 'Snippets' }));
    await user.click(await screen.findByRole('button', { name: 'Inserir Últimos 30 dias' }));

    expect(onInsert).toHaveBeenCalledTimes(1);
    expect(onInsert).toHaveBeenCalledWith("WHERE o.created_at >= date('now', '-30 day')");

    await waitFor(() => {
      expect(screen.queryByLabelText('Buscar snippets…')).not.toBeInTheDocument();
    });
  });
});

describe('SnippetsMenu — save selection as a snippet', () => {
  it('disables the action while nothing is selected', async () => {
    const user = userEvent.setup();
    renderMenu({ selection: '' });

    await user.click(screen.getByRole('button', { name: 'Snippets' }));

    expect(
      await screen.findByRole('button', { name: 'Salvar seleção como snippet' }),
    ).toBeDisabled();
    expect(screen.getByText('Selecione um trecho de SQL no editor para salvá-lo.')).toBeVisible();
  });

  it('opens the dialog seeded from the selection and posts it', async () => {
    const user = userEvent.setup();
    const posted: unknown[] = [];
    server.use(
      http.get('*/api/v1/collections', () =>
        HttpResponse.json({
          data: [
            { ulid: 'finance', name: 'Financeiro', permissions: { canEdit: true } },
            { ulid: 'board', name: 'Diretoria', permissions: { canEdit: false } },
          ],
        }),
      ),
      http.post('*/api/v1/snippets', async ({ request }) => {
        const body = await request.json();
        posted.push(body);
        return HttpResponse.json(
          { data: { ...(body as object), ulid: '01jz0000000000000000000003' } },
          { status: 201 },
        );
      }),
    );

    renderMenu({ selection: 'WHERE o.status = :status' });

    await user.click(screen.getByRole('button', { name: 'Snippets' }));
    await user.click(await screen.findByRole('button', { name: 'Salvar seleção como snippet' }));

    // The dialog opens with the SELECTION already in the body field.
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('Salvar snippet');
    expect(screen.getByLabelText('SQL')).toHaveValue('WHERE o.status = :status');

    await user.type(screen.getByLabelText('Nome'), 'Filtro de status');
    await user.type(screen.getByLabelText('Descrição (opcional)'), 'Reaproveitável');
    // Only the folders where the person writes are for choosing.
    expect(await screen.findByRole('radio', { name: 'Diretoria' })).toBeDisabled();
    await user.click(screen.getByRole('radio', { name: 'Financeiro' }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0]).toEqual({
      name: 'Filtro de status',
      description: 'Reaproveitável',
      collectionUlid: 'finance',
      sql: 'WHERE o.status = :status',
      params: [{ name: 'status', kind: 'value', type: 'string' }],
    });
  });

  it('asks again before it goes to where more people see it', async () => {
    const user = userEvent.setup();
    const sent: unknown[] = [];
    server.use(
      http.get('*/api/v1/snippets', () =>
        HttpResponse.json({
          data: [
            {
              ulid: '01jz0000000000000000000009',
              name: 'Margem',
              description: null,
              sql: 'revenue - cost',
              collection: { ulid: 'finance', name: 'Financeiro' },
              canEdit: true,
            },
          ],
        }),
      ),
      http.patch('*/api/v1/snippets/:ulid', async ({ request }) => {
        const body = (await request.json()) as { confirmAccess?: boolean };
        sent.push(body);
        return body.confirmAccess
          ? HttpResponse.json({ data: {} })
          : HttpResponse.json(
              {
                error: {
                  code: 'access.opens',
                  message: 'm',
                  details: { everybody: true, people: 3 },
                },
              },
              { status: 409 },
            );
      }),
    );
    renderMenu({ selection: '' });

    await user.click(screen.getByRole('button', { name: 'Snippets' }));
    await user.click(await screen.findByRole('button', { name: /Editar/ }));
    await user.click(await screen.findByRole('radio', { name: 'Sem coleção' }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Mover mesmo assim' }));
    await waitFor(() => expect(sent).toHaveLength(2));
    expect(sent[1]).toMatchObject({ collectionUlid: null, confirmAccess: true });
  });

  it('will not submit a snippet without a name', async () => {
    const user = userEvent.setup();
    renderMenu({ selection: 'WHERE 1 = 1' });

    await user.click(screen.getByRole('button', { name: 'Snippets' }));
    await user.click(await screen.findByRole('button', { name: 'Salvar seleção como snippet' }));
    await screen.findByRole('dialog');

    expect(screen.getByRole('button', { name: 'Salvar' })).toBeDisabled();
  });
});
