import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import type { OrganizationRole } from '@/features/organizations/types';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { useMoving } from '../move-store';
import { CollectionsPage } from '../pages/CollectionsPage';

const permissions = { canEdit: true, canManageAccess: true };
const folder = (ulid: string, name: string, more = {}) => ({
  ulid,
  name,
  color: 'blue',
  restricted: false,
  parentUlid: null,
  official: false,
  permissions,
  counts: { dashboards: 0, widgets: 0, datasets: 0 },
  ...more,
});

let role: OrganizationRole = 'owner';
let deleted: unknown[] = [];
let unused: Record<string, unknown>;

setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership(role) })),
  http.get('*/api/v1/collections', () =>
    HttpResponse.json({
      data: [
        folder('sales', 'Vendas', { official: true }),
        folder('south', 'Sul', { parentUlid: 'sales', restricted: true }),
        folder('own', 'Ana', { person: { ulid: 'ana', name: 'Ana', you: true }, restricted: true }),
      ],
    }),
  ),
  http.get('*/api/v1/dashboards', ({ request }) =>
    HttpResponse.json({
      data:
        new URL(request.url).searchParams.get('collection') === 'sales'
          ? [
              { ulid: 'board', name: 'Resumo', permissions },
              { ulid: 'closed', name: 'Fechado', permissions: { ...permissions, canEdit: false } },
            ]
          : [],
      meta: { page: 1, perPage: 100, total: 0 },
    }),
  ),
  http.get('*/api/v1/widgets', () =>
    HttpResponse.json({
      data: [{ ulid: 'card', name: 'Receita', permissions }],
      meta: { total: 1 },
    }),
  ),
  http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [] })),
  http.get('*/api/v1/collections/unused', () => HttpResponse.json({ data: unused })),
  http.post('*/api/v1/collections/trash', async ({ request }) => {
    deleted.push(await request.json());
    return HttpResponse.json({ data: { count: 2 } });
  }),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  role = 'owner';
  deleted = [];
  unused = { counting: true, days: 30, items: [], more: false };
  useMoving.setState({ moving: null });
});

function open(address: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const router = createMemoryRouter(
    [{ path: '/collections/:ulid?', element: <CollectionsPage /> }],
    {
      initialEntries: [address],
    },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

describe('The page of folders', () => {
  it('shows what is in a folder, of every kind, and the way to it', async () => {
    open('/collections/sales');
    expect(await screen.findByRole('link', { name: 'Resumo' })).toHaveAttribute(
      'href',
      '/dashboards/board',
    );
    expect(screen.getByRole('link', { name: 'Receita' })).toBeVisible();
    expect(screen.getByRole('link', { name: 'Sul' })).toHaveAttribute('href', '/collections/south');
    expect(screen.queryByRole('link', { name: 'Ana' })).not.toBeInTheDocument();
    const path = screen.getByRole('navigation', { name: 'Caminho da coleção' });
    expect(within(path).getByText('Vendas')).toHaveAttribute('aria-current', 'page');
  });

  it('moves and deletes several at once, only the ones that the member may change', async () => {
    const user = userEvent.setup();
    open('/collections/sales');
    expect(await screen.findByRole('checkbox', { name: 'Escolher Fechado' })).toBeDisabled();
    await user.click(screen.getByRole('checkbox', { name: 'Escolher todos' }));
    expect(screen.getByText('3 escolhidos')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Mover…' }));
    expect(useMoving.getState().moving).toMatchObject({
      from: 'sales',
      items: [{ ulid: 'south' }, { ulid: 'board' }, { ulid: 'card' }],
    });

    await user.click(screen.getByRole('checkbox', { name: 'Escolher Sul' }));
    await user.click(screen.getAllByRole('button', { name: 'Excluir' }).at(-1)!);
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent('Excluir 2 itens?');
    await user.click(within(dialog).getByRole('button', { name: 'Excluir' }));
    await waitFor(() =>
      expect(deleted).toEqual([
        {
          items: [
            { type: 'dashboard', ulid: 'board' },
            { type: 'widget', ulid: 'card' },
          ],
        },
      ]),
    );
  });

  it('only reads for a viewer', async () => {
    role = 'viewer';
    open('/collections/sales');
    expect(await screen.findByRole('link', { name: 'Resumo' })).toBeVisible();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Nova coleção' })).not.toBeInTheDocument();
  });

  it('keeps the personal folder where it is', async () => {
    open('/collections/own');
    expect(await screen.findByText(/Só você e os administradores/)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Excluir' })).not.toBeInTheDocument();
  });

  it('says when nobody can tell what is not used', async () => {
    unused = { counting: false, days: 90, items: [], more: false };
    open('/collections?unused');
    expect(await screen.findByText(/O registro de uso está desligado/)).toBeVisible();
  });
});
