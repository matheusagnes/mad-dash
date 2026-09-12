import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { HomeGovernanceSections } from '../components/HomeGovernanceSections';
import type { GovernanceCard, GovernanceHome } from '../types';

function card(name: string, overrides: Partial<GovernanceCard> = {}): GovernanceCard {
  return {
    type: 'dashboard',
    ulid: name.toLowerCase(),
    name,
    description: null,
    collection: null,
    verification: null,
    extra: {},
    favorite: false,
    pinned: false,
    ...overrides,
  };
}

let home: GovernanceHome = { pinned: [], favorites: [], recents: [] };
let reorders: { type: string; ulid: string }[][] = [];

const server = setupTestServer(
  http.get('*/api/v1/governance/home', () => HttpResponse.json({ data: home })),
  http.post('*/api/v1/governance/pins/order', async ({ request }) => {
    const body = (await request.json()) as { items: { type: string; ulid: string }[] };
    reorders.push(body.items);
    return HttpResponse.json({ data: home.pinned });
  }),
  // useCurrentRole — an editor may reorder pins.
  http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: {
        organizations: [{ ulid: 'o1', name: 'Acme', slug: 'acme', role: 'editor', current: true }],
      },
    }),
  ),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function renderSections(ui: ReactElement) {
  reorders = [];
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('HomeGovernanceSections', () => {
  it('shows shared items only once on the dedicated home and omits emptied sections', async () => {
    const shared = card('Receita', { pinned: true, favorite: true });
    home = { pinned: [shared], favorites: [shared], recents: [shared, card('Pedidos')] };
    renderSections(<HomeGovernanceSections deduplicate />);
    expect(await screen.findByText('Receita')).toBeInTheDocument();
    expect(screen.getAllByText('Receita')).toHaveLength(1);
    expect(screen.getByText('Pedidos')).toBeInTheDocument();
    expect(screen.queryByText('Favoritos')).not.toBeInTheDocument();
  });
  it('renders nothing at all when the workspace has none of the three', async () => {
    home = { pinned: [], favorites: [], recents: [] };
    const { container } = renderSections(<HomeGovernanceSections />);

    // A wall of empty boxes is a worse first screen than no boxes.
    await waitFor(() => expect(container.textContent).toBe(''));
  });

  it('shows the three sections, each with its own empty hint', async () => {
    home = { pinned: [], favorites: [card('Receita mensal', { favorite: true })], recents: [] };
    renderSections(<HomeGovernanceSections />);

    expect(await screen.findByText('Receita mensal')).toBeInTheDocument();
    expect(screen.getByText('Fixados')).toBeInTheDocument();
    expect(screen.getByText('Favoritos')).toBeInTheDocument();
    expect(screen.getByText('Vistos recentemente')).toBeInTheDocument();
    expect(screen.getByText(/Nada fixado aqui/)).toBeInTheDocument();
    expect(screen.getByText(/O que você abrir aparece aqui/)).toBeInTheDocument();
  });

  it('reorders pins from the keyboard, not only by dragging', async () => {
    const user = userEvent.setup();
    home = {
      pinned: [card('Primeiro'), card('Segundo')],
      favorites: [],
      recents: [],
    };
    renderSections(<HomeGovernanceSections />);

    const handle = await screen.findByRole('button', {
      name: /Reordenar Segundo/,
    });
    handle.focus();
    await user.keyboard('{ArrowLeft}');

    await waitFor(() => expect(reorders).toHaveLength(1));
    expect(reorders[0].map((item) => item.ulid)).toEqual(['segundo', 'primeiro']);
    expect(server).toBeTruthy();
  });
});
