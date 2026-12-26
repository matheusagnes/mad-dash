import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/usage/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { SearchPage } from '../SearchPage';

const server = setupTestServer();

function answers(role: 'admin' | 'viewer') {
  const asked = vi.fn();
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership(role) })),
    http.get('*/api/v1/organizations/members', () => HttpResponse.json({ data: [] })),
    http.get('*/api/v1/search', ({ request }) => {
      asked(new URL(request.url).search);
      return HttpResponse.json({
        data: {
          widgets: [
            {
              ulid: 'W1',
              name: 'Pedidos <img src=x onerror=alert(1)>',
              description: null,
              extra: { kind: 'sql' },
              updatedAt: '2026-09-09T12:00:00Z',
            },
          ],
        },
      });
    }),
  );
  return asked;
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('waits for something to look for, and looks in the SQL for who edits', async () => {
  const asked = answers('admin');
  renderWithProviders(<SearchPage />, { route: '/search' });
  const inSQL = await screen.findByLabelText('Procurar no SQL');
  await userEvent.click(inSQL);
  expect(asked).not.toHaveBeenCalled();

  await userEvent.type(screen.getByRole('searchbox'), 'orders');
  const link = await screen.findByRole('link', { name: /Pedidos/ });
  expect(link).toHaveAttribute('href', '/widgets/W1/edit');
  expect(link.querySelector('img')).toBeNull();
  await waitFor(() => expect(asked).toHaveBeenLastCalledWith('?limit=100&q=orders&in=sql'));
});

it('has no SQL for who only reads, not even from the address', async () => {
  const asked = answers('viewer');
  renderWithProviders(<SearchPage />, { route: '/search?q=orders&in=sql&type=widgets' });
  await screen.findByRole('link', { name: /Pedidos/ });
  expect(screen.queryByLabelText('Procurar no SQL')).not.toBeInTheDocument();
  expect(asked).toHaveBeenCalledWith('?limit=100&q=orders&types=widgets');
});
