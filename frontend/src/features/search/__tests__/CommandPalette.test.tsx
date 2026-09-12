import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { membership } from '@/test/membership';
import { CommandPalette } from '../components/CommandPalette';
import { emptySearchResults } from '../api';

// jsdom has no ResizeObserver; cmdk observes its list on mount.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

const RESULTS = {
  ...emptySearchResults(),
  dashboards: [{ ulid: 'dash-1', name: 'Receita mensal', description: 'Visão do CFO', extra: {} }],
  widgets: [{ ulid: 'wid-1', name: 'Receita por país', description: null, extra: { kind: 'sql' } }],
};

let lastQuery: string | null = null;

const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership() })),
  http.get('*/api/v1/search', ({ request }) => {
    lastQuery = new URL(request.url).searchParams.get('q');
    return HttpResponse.json({ data: RESULTS });
  }),
  // Favorites and recents have their own palette groups (features/governance);
  // the palette reads them once when it opens.
  http.get('*/api/v1/governance/home', () =>
    HttpResponse.json({ data: { pinned: [], favorites: [], recents: [] } }),
  ),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

/** Shows the current path so navigation can be asserted. */
function LocationProbe() {
  const location = useLocation();
  return <div data-testid="path">{location.pathname}</div>;
}

function renderPalette() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/dashboards']}>
        <CommandPalette open onOpenChange={() => {}} />
        <Routes>
          <Route path="*" element={<LocationProbe />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('CommandPalette', () => {
  it('opens a reader search result directly in the saved-analysis reader', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership('viewer') })),
    );
    renderPalette();
    const user = userEvent.setup();
    await user.type(screen.getByPlaceholderText(/Buscar dashboards/), 'receita');
    await user.click(await screen.findByText('Receita por país'));
    expect(screen.getByTestId('path')).toHaveTextContent('/widgets/wid-1');
    expect(screen.getByTestId('path')).not.toHaveTextContent('/edit');
  });

  it('keeps data browsing while hiding query creation for readers', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership('viewer') })),
    );
    renderPalette();
    const user = userEvent.setup();
    await user.type(screen.getByPlaceholderText(/Buscar dashboards/), 'explorar');
    await screen.findByText('Explorar dados');
    expect(screen.queryByText('Explorar', { exact: true })).not.toBeInTheDocument();
  });
  it('asks for at least two characters before querying', async () => {
    const user = userEvent.setup();
    lastQuery = null;
    renderPalette();

    expect(screen.getByText('Digite pelo menos 2 caracteres.')).toBeInTheDocument();

    await user.type(screen.getByPlaceholderText(/Buscar dashboards/), 'r');
    // Debounced AND below the minimum — nothing goes out.
    await new Promise((resolve) => setTimeout(resolve, 400));
    expect(lastQuery).toBeNull();
  });

  it('debounces the term and renders the grouped results', async () => {
    const user = userEvent.setup();
    lastQuery = null;
    renderPalette();

    await user.type(screen.getByPlaceholderText(/Buscar dashboards/), 'receita');

    await waitFor(() => expect(lastQuery).toBe('receita'));

    // Group headings come from the palette namespace, hits from the server.
    expect(await screen.findByText('Dashboards')).toBeInTheDocument();
    expect(screen.getByText('Receita mensal')).toBeInTheDocument();
    expect(screen.getByText('Visão do CFO')).toBeInTheDocument();
    expect(screen.getByText('Widgets')).toBeInTheDocument();
    expect(screen.getByText('Receita por país')).toBeInTheDocument();
    // No description → the group's metadata is the secondary line.
    expect(screen.getByText('sql')).toBeInTheDocument();
  });

  it('navigates to the widget builder when a widget hit is chosen', async () => {
    const user = userEvent.setup();
    renderPalette();

    await user.type(screen.getByPlaceholderText(/Buscar dashboards/), 'receita');
    const hit = await screen.findByText('Receita por país');

    await user.click(hit);

    await waitFor(() =>
      expect(screen.getByTestId('path')).toHaveTextContent('/widgets/wid-1/edit'),
    );
  });

  it('navigates a dashboard hit to its view page', async () => {
    const user = userEvent.setup();
    renderPalette();

    await user.type(screen.getByPlaceholderText(/Buscar dashboards/), 'receita');
    await user.click(await screen.findByText('Receita mensal'));

    await waitFor(() => expect(screen.getByTestId('path')).toHaveTextContent('/dashboards/dash-1'));
  });

  it('reports an empty result set', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('*/api/v1/search', () => HttpResponse.json({ data: emptySearchResults() })),
    );
    renderPalette();

    await user.type(screen.getByPlaceholderText(/Buscar dashboards/), 'zzz');

    expect(await screen.findByText('Nenhum resultado encontrado.')).toBeInTheDocument();
  });
});
