import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { renderWithProviders } from '../__tests__/test-utils';
import { useEditorStore } from '../editor-store';
import { SectionDialog } from './SectionDialog';

const cards = [
  { ulid: 'a', name: 'Receita', kind: 'model' },
  { ulid: 'b', name: 'Pedidos', kind: 'model' },
];

setupTestServer(
  http.get('*/api/v1/widgets', ({ request }) => {
    const search = new URL(request.url).searchParams.get('search') ?? '';
    // Without a search, only the first page of a long library.
    const found = search === '' ? cards.slice(0, 1) : cards.filter((c) => c.name.includes(search));
    return HttpResponse.json({ data: found });
  }),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('finds a card that is not on the first page, and keeps the ones already chosen', async () => {
  const user = userEvent.setup();
  const addItems = vi.spyOn(useEditorStore.getState(), 'addItems').mockImplementation(() => {});
  const onClose = vi.fn();
  renderWithProviders(<SectionDialog used={[]} onClose={onClose} />);
  await user.selectOptions(await screen.findByLabelText('Lugar 1'), 'a');
  expect(screen.queryByRole('option', { name: 'Pedidos' })).toBeNull();
  await user.type(screen.getByLabelText('Buscar cartões pelo nome'), 'Pedidos');
  await waitFor(() =>
    expect(screen.getAllByRole('option', { name: 'Pedidos' })).not.toHaveLength(0),
  );
  await user.selectOptions(screen.getByLabelText('Lugar 2'), 'b');
  expect(screen.getByLabelText('Lugar 1')).toHaveValue('a');
  await user.click(screen.getByRole('button', { name: /Adicionar/ }));
  const widgets = addItems.mock.calls[0]![0].flatMap((item) =>
    'widget' in item ? [item.widget] : [],
  );
  expect(widgets).toEqual(['a', 'b']);
  expect(onClose).toHaveBeenCalled();
});
