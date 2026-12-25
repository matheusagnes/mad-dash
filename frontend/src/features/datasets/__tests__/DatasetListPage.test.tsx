import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { membership } from '@/test/membership';
import { DatasetListPage } from '../pages/DatasetListPage';
import { DATASET_ULID, makeDataset } from './fixtures';

// jsdom has no ResizeObserver; Radix needs one.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

// Radix's dropdown menu probes pointer capture and scrolls the focused item.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership() })),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function renderList() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <DatasetListPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('DatasetListPage', () => {
  it('keeps reader models and favorites available without creation or deletion controls', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership('viewer') })),
      http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [makeDataset()] })),
    );
    renderList();
    expect(await screen.findByRole('link', { name: makeDataset().name })).toHaveAttribute(
      'href',
      `/models/${DATASET_ULID}`,
    );
    expect(screen.queryByRole('button', { name: 'Novo modelo' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Ações' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Excluir/ })).not.toBeInTheDocument();
  });

  it('shows a model that cannot be read beside the others', async () => {
    const broken = {
      ...makeDataset(),
      ulid: 'broken',
      name: 'Quebrado',
      definition: null,
      unreadable: true,
    };
    server.use(
      http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [broken, makeDataset()] })),
    );
    renderList();
    expect(await screen.findByRole('link', { name: 'Quebrado' })).toBeVisible();
    expect(screen.getByRole('link', { name: makeDataset().name })).toBeVisible();
    expect(screen.getAllByText(/Não dá para ler/)).toHaveLength(1);
  });

  it('does not offer model creation in an empty reader library', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership('viewer') })),
      http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [] })),
    );
    renderList();
    expect(await screen.findByText(/Nenhum modelo está disponível/)).toBeVisible();
    expect(
      screen.queryByRole('button', { name: /Criar modelo|Novo modelo/ }),
    ).not.toBeInTheDocument();
  });

  it.each(['editor', 'admin', 'owner'] as const)(
    'shows deletion only for administrators: %s',
    async (role) => {
      server.use(
        http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership(role) })),
        http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [makeDataset()] })),
      );
      renderList();
      await screen.findByRole('button', { name: 'Novo modelo' });
      const remove = screen.queryByRole('button', { name: /Excluir/ });
      if (role === 'editor') expect(remove).not.toBeInTheDocument();
      else expect(remove).toBeVisible();
    },
  );
  it('offers "Explorar este modelo" in the card menu, deep-linked by ulid', async () => {
    // /explore?model=<ulid> already existed and nothing linked to it, which
    // made ad-hoc exploration reachable only by typing a URL.
    const user = userEvent.setup();
    server.use(http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [makeDataset()] })));

    renderList();
    await user.click(await screen.findByRole('button', { name: 'Ações' }));

    expect(await screen.findByRole('menuitem', { name: 'Explorar este modelo' })).toHaveAttribute(
      'href',
      `/explore?model=${DATASET_ULID}`,
    );
  });
});
