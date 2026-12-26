import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { MoveDialog } from '../components/MoveDialog';
import { MoveToCollectionMenu } from '../components/MoveToCollection';
import { moveItems, useMoving } from '../move-store';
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

const folder = (ulid: string, name: string, more: Partial<Collection> = {}): Collection => ({
  ulid,
  name,
  slug: ulid,
  description: null,
  color: 'green',
  restricted: false,
  parentUlid: null,
  official: false,
  counts: { dashboards: 1, widgets: 1, datasets: 1 },
  createdAt: null,
  updatedAt: null,
  ...more,
});

let sent: Record<string, unknown>[] = [];
let answer: () => Response;

setupTestServer(
  http.get('*/api/v1/collections', () =>
    HttpResponse.json({
      data: [
        folder('finance', 'Financeiro'),
        folder('taxes', 'Impostos', { parentUlid: 'finance' }),
        folder('readonly', 'Diretoria', {
          permissions: { canEdit: false, canManageAccess: false },
        }),
      ],
    }),
  ),
  http.post('*/api/v1/collections/move', async ({ request }) => {
    sent.push((await request.json()) as Record<string, unknown>);
    return answer();
  }),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  sent = [];
  answer = () => HttpResponse.json({ data: { count: 1 } });
  useMoving.setState({ moving: null });
});

function show() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MoveToCollectionMenu
        kind="widgets"
        ulid="wid-1"
        name="Receita"
        current={null}
        label="Ações"
      />
      <MoveDialog />
    </QueryClientProvider>,
  );
}

const widget = { type: 'widget', ulid: 'wid-1' };

describe('Moving to a folder', () => {
  it('opens from the menu of a card, with the tree of folders', async () => {
    const user = userEvent.setup();
    show();
    await user.click(screen.getByRole('button', { name: 'Ações' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Mover…' }));
    expect(await screen.findByRole('radio', { name: 'Sem coleção' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Diretoria' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Mover' })).toBeDisabled();

    await user.click(screen.getByRole('radio', { name: 'Impostos' }));
    await user.click(screen.getByRole('button', { name: 'Mover' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(sent).toEqual([{ items: [widget], collectionUlid: 'taxes' }]);
  });

  it('says who else will see it, and asks again for another folder', async () => {
    const user = userEvent.setup();
    answer = () =>
      HttpResponse.json(
        { error: { code: 'access.opens', message: '', details: { everybody: false, people: 3 } } },
        { status: 409 },
      );
    show();
    moveItems([{ type: 'widget', ulid: 'wid-1', name: 'Receita' }], 'taxes');
    await user.click(await screen.findByRole('radio', { name: 'Financeiro' }));
    await user.click(screen.getByRole('button', { name: 'Mover' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('mais 3 pessoas');

    await user.click(screen.getByRole('radio', { name: 'Sem coleção' }));
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Mover' }));
    await user.click(await screen.findByRole('button', { name: 'Mover mesmo assim' }));
    expect(sent).toEqual([
      { items: [widget], collectionUlid: 'finance' },
      { items: [widget], collectionUlid: null },
      { items: [widget], collectionUlid: null, confirmAccess: true },
    ]);
  });

  it('does not offer a folder to itself', async () => {
    show();
    moveItems([{ type: 'collection', ulid: 'finance', name: 'Financeiro' }], null);
    expect(await screen.findByRole('radio', { name: 'Financeiro' })).toBeDisabled();
    expect(screen.getByRole('radio', { name: 'Impostos' })).toBeDisabled();
  });
});
