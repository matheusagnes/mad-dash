import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, renderHook, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { MoveToCollectionMenu } from '../components/MoveToCollection';
import { useMoveToCollection } from '../queries';
import type { Collection } from '../types';

// jsdom has no ResizeObserver / pointer capture; Radix menus need both.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

const FINANCE: Collection = {
  ulid: 'col-finance',
  name: 'Financeiro',
  slug: 'financeiro',
  description: null,
  color: 'green',
  restricted: false,
  counts: { dashboards: 1, widgets: 1, datasets: 1 },
  createdAt: null,
  updatedAt: null,
};

const server = setupTestServer(
  http.get('*/api/v1/collections', () => HttpResponse.json({ data: [FINANCE] })),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function renderMenu(current: Collection | null = null) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MoveToCollectionMenu kind="widgets" ulid="wid-1" current={current} label="Ações" />
    </QueryClientProvider>,
  );
}

/** Opens the ⋯ menu and its "Move to collection…" submenu. */
async function openSubmenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: 'Ações' }));
  await user.click(await screen.findByText('Mover para coleção…'));
}

describe('MoveToCollectionMenu', () => {
  it('lists the collections plus an uncollect entry', async () => {
    const user = userEvent.setup();
    renderMenu();

    await openSubmenu(user);

    expect(await screen.findByText('Financeiro')).toBeInTheDocument();
    expect(screen.getByText('Sem coleção')).toBeInTheDocument();
  });

  it('files an item through the ITEM endpoint, and uncollects with an explicit null', async () => {
    // Driven through the hook rather than the submenu: Radix sub-menus need
    // real pointer geometry that jsdom does not provide, and the contract
    // worth pinning is the request the menu makes, not Radix's own behaviour.
    const calls: Array<{ url: string; body: Record<string, unknown> }> = [];

    server.use(
      http.patch('*/api/v1/widgets/:ulid', async ({ request }) => {
        calls.push({
          url: new URL(request.url).pathname,
          body: (await request.json()) as Record<string, unknown>,
        });
        return HttpResponse.json({ data: {} });
      }),
    );

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useMoveToCollection('widgets'), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });

    result.current.mutate({ ulid: 'wid-1', collectionUlid: 'col-finance' });
    await waitFor(() => expect(calls).toHaveLength(1));

    result.current.mutate({ ulid: 'wid-1', collectionUlid: null });
    await waitFor(() => expect(calls).toHaveLength(2));

    expect(calls).toEqual([
      { url: '/api/v1/widgets/wid-1', body: { collectionUlid: 'col-finance' } },
      { url: '/api/v1/widgets/wid-1', body: { collectionUlid: null } },
    ]);
  });
});
