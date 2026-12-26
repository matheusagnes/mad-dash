import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DASH_ULID, makeWidgetSummary } from '../__tests__/fixtures';
import { renderWithProviders } from '../__tests__/test-utils';
import { useEditorStore } from '../editor-store';
import type { LayoutDoc, TextItem } from '../types';
import { DocumentEditor } from './DocumentEditor';

vi.mock('./WidgetCell', () => ({
  WidgetCell: ({ item }: { item: { widget: string } }) => <p>card {item.widget}</p>,
}));

const server = setupTestServer();
const note = (id: string, text: string, over: Partial<TextItem> = {}): TextItem => ({
  kind: 'text',
  id,
  text,
  variant: 'text',
  x: 0,
  y: 0,
  w: 12,
  h: 2,
  ...over,
});
const saved: LayoutDoc = {
  form: 'document',
  tabs: [],
  items: [
    note('a', 'A receita foi de {{receita.s1.total}}.'),
    { widget: 'w1', x: 0, y: 2, w: 12, h: 4 },
    note('b', 'Fim.'),
  ],
  figures: [{ key: 'receita', widget: 'w9' }],
};

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  useEditorStore.getState().enterEdit(DASH_ULID, saved);
  server.use(
    http.get('*/api/v1/organizations/current', () => HttpResponse.json({ data: {} })),
    http.get('*/api/v1/dashboards/:ulid/figures', () =>
      HttpResponse.json({ data: { figures: { 'receita.s1.total': 'R$ 30,00' }, failed: {} } }),
    ),
    http.get('*/api/v1/widgets', () =>
      HttpResponse.json({ data: [makeWidgetSummary({ ulid: 'w5', name: 'Custo do mês' })] }),
    ),
    http.get('*/api/v1/widgets/w5/figures', () =>
      HttpResponse.json({
        data: [
          { key: 's1', metric: 'Custo', figures: { 's1.name': 'Custo', 's1.total': 'R$ 9,00' } },
        ],
      }),
    ),
  );
});

function Editor({ isInside = false }) {
  const draft = useEditorStore((s) => s.draftLayout);
  const words = useEditorStore((s) => s.draftWords);
  return (
    <DocumentEditor
      dashUlid={DASH_ULID}
      doc={{ tabs: [], items: draft ?? [], ...words }}
      savedLayout={saved}
      filterDefs={[]}
      isInside={isInside}
      loadPicture={() => Promise.reject(new Error('none'))}
      onAddWidget={() => useEditorStore.getState().addWidget('w2')}
      onAddLink={() => {}}
      onAddPicture={() => {}}
      onLinkEdit={() => {}}
    />
  );
}
const part = (at: number, of: number) =>
  within(screen.getByRole('region', { name: `Parte ${at} de ${of}` }));
const keys = () =>
  useEditorStore.getState().draftLayout!.map((item) => ('widget' in item ? item.widget : item.id));

it('tells the numbers that the server gave, and moves, adds and removes its parts', async () => {
  const user = userEvent.setup();
  renderWithProviders(<Editor />);
  expect(await screen.findByText('A receita foi de R$ 30,00.')).toBeInTheDocument();
  expect(screen.getByText('card w1')).toBeInTheDocument();

  expect(part(1, 3).getByRole('button', { name: 'Subir' })).toBeDisabled();
  await user.click(part(3, 3).getByRole('button', { name: 'Subir' }));
  expect(keys()).toEqual(['a', 'b', 'w1']);
  // One under the other, whatever place they had.
  expect(useEditorStore.getState().draftLayout!.map(({ x, y, w }) => [x, y, w])).toEqual([
    [0, 0, 12],
    [0, 2, 12],
    [0, 4, 12],
  ]);

  await user.click(screen.getAllByRole('button', { name: 'Adicionar aqui' })[1]);
  await user.click(await screen.findByRole('menuitem', { name: 'Análise salva' }));
  expect(keys()).toEqual(['a', 'w2', 'b', 'w1']);

  await user.click(part(2, 4).getByRole('button', { name: 'Remover' }));
  expect(keys()).toEqual(['a', 'b', 'w1']);
  expect(useEditorStore.getState().draftDoc()).toMatchObject({
    form: 'document',
    figures: saved.figures,
  });
});

it('writes a new text where it was asked for, with a ready sentence about a question', async () => {
  const user = userEvent.setup();
  renderWithProviders(<Editor />);
  await user.click(screen.getAllByRole('button', { name: 'Adicionar aqui' })[0]);
  await user.click(await screen.findByRole('menuitem', { name: 'Texto' }));
  const box = await screen.findByRole('textbox', { name: 'Conteúdo em markdown' });
  await waitFor(() => expect(box).toHaveFocus());
  await user.keyboard('Oi. ');
  await user.click(screen.getByRole('button', { name: 'Número' }));

  const dialog = within(await screen.findByRole('dialog'));
  await user.click(await dialog.findByRole('button', { name: 'Custo do mês' }));
  await user.click(await dialog.findByRole('button', { name: 'Custo: R$ 9,00 no total.' }));

  const state = useEditorStore.getState();
  expect(state.draftWords.figures).toEqual([
    { key: 'receita', widget: 'w9' },
    { key: 'custo_do_mes', widget: 'w5' },
  ]);
  await waitFor(() =>
    expect((useEditorStore.getState().draftLayout![0] as TextItem).text).toBe(
      'Oi. **{{custo_do_mes.s1.name}}**: {{custo_do_mes.s1.total}} no total.',
    ),
  );
  await user.click(screen.getByRole('button', { name: 'Pronto' }));
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
});

it('makes no picture in the page of another system', async () => {
  const user = userEvent.setup();
  renderWithProviders(<Editor isInside />);
  await user.click(await screen.findByRole('button', { name: i18n.t('documents:add.label') }));
  expect(
    screen.getByRole('menuitem', { name: i18n.t('documents:add.analysis') }),
  ).toBeInTheDocument();
  expect(
    screen.queryByRole('menuitem', { name: i18n.t('documents:add.image') }),
  ).not.toBeInTheDocument();
});
