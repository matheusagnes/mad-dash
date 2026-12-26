/**
 * /trash: what the listing tells the reader, the restore round trip with its
 * toast, the type filter, and the typed confirmation guarding permanent
 * deletion.
 *
 * The role always comes from GET /auth/me (useCurrentRole), so every case
 * stubs that first — an editor must not even be offered the permanent-delete
 * control, which is asserted by its absence rather than by a disabled state.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/usage/__tests__/test-utils';
import { toast } from '@/shared/ui/sonner';
import { setupTestServer } from '@/test/msw';
import { TrashPage } from '../pages/TrashPage';
import type { TrashItem } from '../types';

const server = setupTestServer();

/**
 * GET /auth/me — the only endpoint that reports the caller's role. Defined
 * here rather than borrowed from the usage suite because the trash cares about
 * `editor`, a role that fixture does not model.
 */
function membership(role: 'admin' | 'editor' | 'viewer') {
  return {
    user: { ulid: '01j0000000000000000000usr1', name: 'Ana', email: 'ana@example.com' },
    organizations: [
      {
        ulid: '01j0000000000000000000org1',
        name: 'Acme BI',
        slug: 'acme-bi',
        planCode: 'pro',
        createdAt: '2026-07-01T09:00:00Z',
        role,
        current: true,
      },
    ],
  };
}

const ME = '*/api/v1/auth/me';
const TRASH = '*/api/v1/trash';

function makeItem(overrides: Partial<TrashItem> = {}): TrashItem {
  return {
    type: 'widget',
    ulid: '01j0000000000000000000wdg1',
    name: 'Receita por país',
    deletedAt: '2026-08-16T12:00:00Z',
    expiresAt: '2026-09-15T12:00:00Z',
    deletedBy: { ulid: '01j0000000000000000000usr1', name: 'Ana' },
    impact: [{ key: 'widget.reattach' }],
    ...overrides,
  };
}

/** Stubs /auth/me and the listing; returns the spy that saw every `type`. */
function baseHandlers({
  role = 'admin' as 'admin' | 'editor',
  items = [makeItem()],
}: { role?: 'admin' | 'editor'; items?: TrashItem[] } = {}) {
  const seen = vi.fn();

  server.use(
    http.get(ME, () => HttpResponse.json({ data: membership(role) })),
    http.get(TRASH, ({ request }) => {
      const type = new URL(request.url).searchParams.get('type');
      seen(type);
      const data = type === null ? items : items.filter((item) => item.type === type);
      return HttpResponse.json({
        data,
        meta: {
          page: 1,
          perPage: 25,
          total: data.length,
          retentionDays: 30,
          types: ['dashboard', 'widget'],
        },
      });
    }),
  );

  return seen;
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('TrashPage — listing', () => {
  it('shows who deleted an item, when it expires and what stays broken', async () => {
    baseHandlers();
    renderWithProviders(<TrashPage />, { route: '/trash' });

    expect(await screen.findByText('Receita por país')).toBeInTheDocument();
    expect(screen.getByText(/Excluído por Ana/)).toBeInTheDocument();
    expect(screen.getByText(/Some de vez/)).toBeInTheDocument();
    // The API sent a machine key; the page rendered it in the reader's language.
    expect(screen.getByText(/precisa ser adicionada de novo ao dashboard/)).toBeInTheDocument();
    // The retention window comes from the server, never from a constant here
    // — it appears in the subtitle and again in the footnote.
    expect(screen.getAllByText(/30 dias/).length).toBeGreaterThan(0);
  });

  it('lists a deleted notification channel and warns that it comes back unwired', async () => {
    baseHandlers({
      items: [
        makeItem({
          type: 'channel',
          ulid: '01j0000000000000000000chn1',
          name: '#vendas',
          impact: [{ key: 'channel.detached' }],
        }),
      ],
    });
    renderWithProviders(<TrashPage />, { route: '/trash' });

    expect(await screen.findByText('Canais de notificação')).toBeInTheDocument();
    expect(screen.getByText('#vendas')).toBeInTheDocument();
    // The restore is honest about what it does NOT bring back.
    expect(screen.getByText(/precisam ser reconectados/)).toBeInTheDocument();
  });

  it('renders an empty state when nothing was deleted', async () => {
    baseHandlers({ items: [] });
    renderWithProviders(<TrashPage />, { route: '/trash' });

    expect(await screen.findByText('A lixeira está vazia')).toBeInTheDocument();
  });

  it('refetches when the type filter changes', async () => {
    const seen = baseHandlers({
      items: [makeItem(), makeItem({ type: 'dashboard', ulid: 'dsh1', name: 'Visão executiva' })],
    });
    renderWithProviders(<TrashPage />, { route: '/trash' });
    const user = userEvent.setup();

    expect(await screen.findByText('Receita por país')).toBeInTheDocument();
    expect(screen.getByText('Visão executiva')).toBeInTheDocument();
    await waitFor(() => expect(seen).toHaveBeenCalledWith(null));

    await user.click(screen.getByRole('combobox', { name: 'Tipo de item' }));
    await user.click(await screen.findByRole('option', { name: 'Dashboards' }));

    await waitFor(() => expect(seen).toHaveBeenCalledWith('dashboard'));
    await waitFor(() => expect(screen.queryByText('Receita por país')).not.toBeInTheDocument());
  });
});

describe('TrashPage — restore', () => {
  it('restores and reports what still has to be done by hand', async () => {
    baseHandlers();
    const restored = vi.fn();

    server.use(
      http.post('*/api/v1/trash/widget/:ulid/restore', ({ params }) => {
        restored(params.ulid);
        return HttpResponse.json({
          data: {
            type: 'widget',
            ulid: params.ulid,
            name: 'Receita por país',
            notes: [{ key: 'widget.reattach' }],
          },
        });
      }),
    );

    // The Toaster itself is mounted by the studio shell, not by this page, so
    // the toast is asserted at its call site.
    const success = vi.spyOn(toast, 'success');

    renderWithProviders(<TrashPage />, { route: '/trash' });
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Restaurar' }));

    await waitFor(() => expect(restored).toHaveBeenCalledWith('01j0000000000000000000wdg1'));
    await waitFor(() =>
      expect(success).toHaveBeenCalledWith(
        '“Receita por país” restaurado',
        expect.objectContaining({
          // The note the API sent, rendered in the reader's language, plus a
          // link straight to the object that came back.
          description: expect.stringContaining('adicionada de novo ao dashboard'),
          action: expect.objectContaining({ label: 'Abrir' }),
        }),
      ),
    );
  });
});

describe('TrashPage — permanent delete', () => {
  it('is not offered to an editor', async () => {
    baseHandlers({ role: 'editor' });
    renderWithProviders(<TrashPage />, { route: '/trash' });

    expect(await screen.findByText('Receita por país')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Restaurar' })).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Excluir “Receita por país” definitivamente/ }),
    ).not.toBeInTheDocument();
  });

  it('stays disabled until the name is typed exactly', async () => {
    baseHandlers();
    const purged = vi.fn();

    server.use(
      http.delete('*/api/v1/trash/widget/:ulid', ({ params }) => {
        purged(params.ulid);
        return new HttpResponse(null, { status: 204 });
      }),
    );

    renderWithProviders(<TrashPage />, { route: '/trash' });
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole('button', { name: /Excluir “Receita por país” definitivamente/ }),
    );

    const confirm = await screen.findByRole('button', { name: 'Excluir definitivamente' });
    expect(confirm).toBeDisabled();

    const field = screen.getByLabelText(/Digite Receita por país para confirmar/);
    await user.type(field, 'Receita');
    expect(confirm).toBeDisabled();

    await user.type(field, ' por país');
    await waitFor(() => expect(confirm).toBeEnabled());

    // Enter in the text goes to the button, and deletes nothing by itself.
    await user.type(field, '{Enter}');
    expect(confirm).toHaveFocus();
    expect(purged).not.toHaveBeenCalled();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(purged).toHaveBeenCalledWith('01j0000000000000000000wdg1'));
  });
});
