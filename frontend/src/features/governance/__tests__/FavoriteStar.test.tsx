import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { FavoriteStar } from '../components/FavoriteStar';

/**
 * The star's contract: it flips BEFORE the request (starring must never make
 * anybody wait), it sends the DESIRED state as PUT/DELETE (so a retry is not an
 * undo), and it reverts when the server refuses.
 */
let calls: { method: string; url: string }[] = [];

const server = setupTestServer(
  http.put('*/api/v1/governance/favorites/:type/:ulid', ({ request }) => {
    calls.push({ method: 'PUT', url: request.url });
    return HttpResponse.json({ data: {} });
  }),
  http.delete('*/api/v1/governance/favorites/:type/:ulid', ({ request }) => {
    calls.push({ method: 'DELETE', url: request.url });
    return HttpResponse.json({ data: {} });
  }),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function renderStar(ui: ReactElement) {
  calls = [];
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('FavoriteStar', () => {
  it('fills optimistically and PUTs the desired state', async () => {
    const user = userEvent.setup();
    renderStar(
      <FavoriteStar type="dashboard" ulid="dash-1" name="Receita mensal" favorite={false} />,
    );

    const star = screen.getByRole('button', { name: 'Favoritar Receita mensal' });
    expect(star).toHaveAttribute('aria-pressed', 'false');

    await user.click(star);

    // Flipped without waiting for the network.
    expect(
      screen.getByRole('button', { name: 'Remover Receita mensal dos favoritos' }),
    ).toHaveAttribute('aria-pressed', 'true');

    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].method).toBe('PUT');
    expect(calls[0].url).toContain('/api/v1/governance/favorites/dashboard/dash-1');
  });

  it('unstars an already starred item with DELETE', async () => {
    const user = userEvent.setup();
    renderStar(<FavoriteStar type="dataset" ulid="ds-1" name="Pedidos" favorite />);

    await user.click(screen.getByRole('button', { name: 'Remover Pedidos dos favoritos' }));

    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].method).toBe('DELETE');
    expect(calls[0].url).toContain('/api/v1/governance/favorites/dataset/ds-1');
  });

  it('reverts when the server refuses', async () => {
    const user = userEvent.setup();
    server.use(
      http.put('*/api/v1/governance/favorites/:type/:ulid', () =>
        HttpResponse.json({ error: { code: 'internal.error', message: 'nope' } }, { status: 500 }),
      ),
    );

    renderStar(<FavoriteStar type="widget" ulid="w-1" name="Receita" favorite={false} />);

    await user.click(screen.getByRole('button', { name: 'Favoritar Receita' }));

    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Favoritar Receita' })).toHaveAttribute(
        'aria-pressed',
        'false',
      ),
    );
  });
});
