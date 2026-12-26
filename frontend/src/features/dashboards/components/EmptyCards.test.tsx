import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '../__tests__/test-utils';
import { useEditorStore } from '../editor-store';
import type { DashboardFilterDef, LayoutDoc } from '../types';
import { Canvas } from './Canvas';

const answers = vi.hoisted(() => ({ rows: 0, fails: false }));
vi.mock('../api', async (load) => {
  const original = await load<typeof import('../api')>();
  return {
    ...original,
    dashboardsApi: {
      ...original.dashboardsApi,
      render: async () => {
        if (answers.fails) throw new Error('offline');
        return {
          block: { type: 'table', columns: [{ key: 'a', label: 'A' }], rows: [] },
          meta: {
            rowCount: answers.rows,
            truncated: false,
            execMs: 1,
            cache: 'miss',
            warnings: [],
          },
        };
      },
    },
  };
});

const defs: DashboardFilterDef[] = [{ key: 'uf', label: 'UF', type: 'text' }];
const doc: LayoutDoc = {
  tabs: [],
  items: [
    { widget: 'w1', x: 0, y: 0, w: 6, h: 4, style: { hideEmpty: true } },
    { kind: 'text', id: 'n1', x: 0, y: 4, w: 6, h: 2, variant: 'text', text: 'Só {{uf}}' },
  ],
};
const draw = (editMode = false) =>
  renderWithProviders(
    <Canvas doc={doc} tabId={null} dashUlid="d1" filterDefs={defs} editMode={editMode} />,
  );
const card = () => document.querySelector('[data-widget="w1"]');

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  Object.assign(answers, { rows: 0, fails: false });
  useEditorStore.setState({ dashboardUlid: 'd1', filterValues: {}, drillStack: [] });
});

it('takes away a card without rows, and brings it back when a filter finds some', async () => {
  draw();
  await waitFor(() => expect(card()).toBeNull());
  answers.rows = 3;
  act(() => useEditorStore.getState().setFilters({ uf: '<b>SP</b>' }));
  await waitFor(() => expect(card()).not.toBeNull());
  // What somebody typed in a filter is a text, and never a part of the page.
  expect(screen.getByText(/Só <b>SP<\/b>/)).toBeInTheDocument();
});

it('never takes an error for nothing', async () => {
  answers.fails = true;
  draw();
  await screen.findByRole('button', { name: 'Tentar novamente' });
  expect(card()).not.toBeNull();
});

it('shows the author every card', async () => {
  draw(true);
  await act(() => new Promise((done) => setTimeout(done, 50)));
  expect(card()).not.toBeNull();
});

it('lets the author change a text on a narrow screen, where nothing is dragged', async () => {
  const width = vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(390);
  try {
    draw(true);
    expect(await screen.findByRole('button', { name: 'Editar texto' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remover texto' })).toBeInTheDocument();
  } finally {
    width.mockRestore();
  }
});

it('keeps the card that has the filter, or nobody could undo it', async () => {
  const user = userEvent.setup();
  renderWithProviders(
    <Canvas
      doc={doc}
      tabId={null}
      dashUlid="d1"
      filterDefs={[{ ...defs[0], in: 'w1' }]}
      editMode={false}
    />,
  );
  await user.type(await screen.findByRole('textbox', { name: 'UF' }), 'SP{Enter}');
  expect(useEditorStore.getState().filterValues).toEqual({ uf: 'SP' });
  expect(card()).not.toBeNull();
});

it('writes a filter in the address of a link, as one piece of it', () => {
  useEditorStore.setState({ filterValues: { uf: '../x?<img src=x onerror=alert(1)>' } });
  const link = { ...doc.items[1], variant: 'link', title: 'Pedido', text: '' };
  const url = 'https://erp.example/orders/{{uf}}';
  renderWithProviders(
    <Canvas
      doc={{ tabs: [], items: [{ ...link, url } as LayoutDoc['items'][number]] }}
      tabId={null}
      dashUlid="d1"
      filterDefs={defs}
      editMode={false}
    />,
  );
  expect(screen.getByRole('link').getAttribute('href')).toBe(
    'https://erp.example/orders/..%2Fx%3F%3Cimg%20src%3Dx%20onerror%3Dalert(1)%3E',
  );
});
