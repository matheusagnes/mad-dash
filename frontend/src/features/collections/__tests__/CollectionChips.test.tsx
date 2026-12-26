import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { CollectionChips } from '../components/CollectionChips';
import type { Collection } from '../types';

const FINANCE: Collection = {
  ulid: 'col-finance',
  name: 'Financeiro',
  slug: 'financeiro',
  description: null,
  color: 'green',
  restricted: false,
  parentUlid: null,
  official: false,
  counts: { dashboards: 3, widgets: 7, datasets: 1 },
  createdAt: null,
  updatedAt: null,
};

const OPS: Collection = {
  ulid: 'col-ops',
  name: 'Operações',
  slug: 'operacoes',
  description: null,
  color: 'blue',
  restricted: false,
  parentUlid: null,
  official: false,
  counts: { dashboards: 0, widgets: 2, datasets: 5 },
  createdAt: null,
  updatedAt: null,
};

const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('owner') })),
  http.get('*/api/v1/collections', () => HttpResponse.json({ data: [FINANCE, OPS] })),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function renderChips(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('CollectionChips', () => {
  it('keeps collection filters available to viewers without create, rename or delete controls', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('viewer') })),
    );
    renderChips(<CollectionChips kind="widgets" value={FINANCE.ulid} onChange={() => {}} />);
    expect(await screen.findByRole('button', { name: /Financeiro/ })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Nova coleção' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Renomear|Excluir/ })).not.toBeInTheDocument();
  });

  it('renders the fixed chips plus one per collection, with this kind’s count', async () => {
    renderChips(<CollectionChips kind="widgets" value="" onChange={() => {}} />);

    expect(screen.getByRole('button', { name: 'Todos' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: 'Sem coleção' })).toBeInTheDocument();

    // The widgets count (7 / 2), not the dashboards or datasets one.
    const finance = await screen.findByRole('button', { name: /Financeiro/ });
    expect(finance).toHaveTextContent('7');
    expect(await screen.findByRole('button', { name: /Operações/ })).toHaveTextContent('2');
  });

  it('marks a restricted collection with a lock', async () => {
    server.use(
      http.get('*/api/v1/collections', () =>
        HttpResponse.json({ data: [{ ...FINANCE, restricted: true }, OPS] }),
      ),
    );

    renderChips(<CollectionChips kind="widgets" value="" onChange={() => {}} />);

    await screen.findByRole('button', { name: /Financeiro/ });
    expect(screen.getAllByLabelText('Acesso restrito')).toHaveLength(1);
  });

  it('reports the selected filter: all → uncollected → a collection ulid', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    renderChips(<CollectionChips kind="dashboards" value="" onChange={onChange} />);

    await user.click(screen.getByRole('button', { name: 'Sem coleção' }));
    expect(onChange).toHaveBeenLastCalledWith('none');

    await user.click(await screen.findByRole('button', { name: /Financeiro/ }));
    expect(onChange).toHaveBeenLastCalledWith('col-finance');
  });

  it('creates a collection from the bar and selects it', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    let created: Record<string, unknown> | null = null;

    server.use(
      http.post('*/api/v1/collections', async ({ request }) => {
        created = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json(
          { data: { ...FINANCE, ulid: 'col-new', name: 'Marketing', color: 'pink' } },
          { status: 201 },
        );
      }),
    );

    renderChips(<CollectionChips kind="dashboards" value="" onChange={onChange} />);

    await user.click(await screen.findByRole('button', { name: /Nova coleção/ }));
    await user.type(await screen.findByLabelText('Nome'), 'Marketing');
    await user.click(screen.getByRole('button', { name: 'Rosa' }));
    await user.click(screen.getByRole('button', { name: 'Criar coleção' }));

    await waitFor(() => expect(created).toEqual({ name: 'Marketing', color: 'pink' }));
    expect(onChange).toHaveBeenLastCalledWith('col-new');
  });

  it('offers rename/delete only for the selected collection', async () => {
    renderChips(<CollectionChips kind="dashboards" value="col-finance" onChange={() => {}} />);

    expect(await screen.findByLabelText('Editar coleção Financeiro')).toBeInTheDocument();
    expect(screen.getByLabelText('Excluir coleção Financeiro')).toBeInTheDocument();
    expect(screen.queryByLabelText('Editar coleção Operações')).not.toBeInTheDocument();
  });
});
