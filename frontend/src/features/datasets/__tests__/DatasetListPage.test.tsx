import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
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

const server = setupTestServer();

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
