/**
 * A widget that came back with zero rows.
 *
 * "Nothing to show" and "your filters removed everything" look identical on a
 * blank chart and mean opposite things — one is a fact about the data, the
 * other is something the reader can undo in one click. The distinction is
 * drawn from what the render payload ALREADY carries (`meta.rowCount`) plus
 * the filter values the session holds; no new server signal was invented.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { WidgetCell } from '../components/WidgetCell';
import { useEditorStore } from '../editor-store';
import { activeFilterKeysForWidget } from '../lib/params';
import { DASH_ULID, filterDef, layoutItem } from './fixtures';
import { renderWithProviders } from './test-utils';

const WIDGET = '01J0WIDGET000000000000CELL';

let rowCount = 0;

setupTestServer(
  http.get(`*/api/v1/widgets/${WIDGET}/render`, () =>
    HttpResponse.json({
      data: {
        widget: { ulid: WIDGET, name: 'Receita por país', kind: 'sql' },
        block: { type: 'table', columns: [{ key: 'c', label: 'c' }], rows: [] },
        columns: [{ name: 'c' }],
      },
      meta: { rowCount, truncated: false, execMs: 3, cache: 'miss', warnings: [] },
    }),
  ),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  rowCount = 0;
  useEditorStore.setState({ filterValues: {}, drillStack: [] });
});

const defs = [filterDef('country', { options: [{ value: 'BR', label: 'Brasil' }] })];

function renderCell(editMode = false) {
  return renderWithProviders(
    <WidgetCell
      item={layoutItem(WIDGET)}
      dashUlid={DASH_ULID}
      filterDefs={defs}
      editMode={editMode}
    />,
  );
}

describe('activeFilterKeysForWidget', () => {
  it('ignores the document defaults — only what the reader applied counts', () => {
    const item = layoutItem(WIDGET);
    const withDefault = [filterDef('country', { default: 'BR' })];

    expect(activeFilterKeysForWidget(withDefault, {}, item)).toEqual([]);
    expect(activeFilterKeysForWidget(withDefault, { country: 'BR' }, item)).toEqual([]);
    expect(activeFilterKeysForWidget(withDefault, { country: 'PT' }, item)).toEqual(['country']);
  });

  it('counts a field binding, which narrows server-side just as much', () => {
    const item = layoutItem(WIDGET, {
      bindings: { country: { target: 'field', field: 'pais' } },
    });
    expect(activeFilterKeysForWidget(defs, { country: 'BR' }, item)).toEqual(['country']);
  });

  it('leaves a card that opted out of the filter alone', () => {
    const item = layoutItem(WIDGET, { bindings: { country: { target: 'ignore' } } });
    expect(activeFilterKeysForWidget(defs, { country: 'BR' }, item)).toEqual([]);
  });
});

describe('WidgetCell with zero rows', () => {
  it('says "sem dados" when nothing is filtering the card', async () => {
    renderCell();

    expect(await screen.findByText('Sem dados')).toBeInTheDocument();
    expect(screen.getByText(/não voltou nenhuma linha/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Limpar filtros' })).not.toBeInTheDocument();
  });

  it('says the filters excluded everything — and offers the way back', async () => {
    useEditorStore.setState({ filterValues: { country: 'PT' } });
    renderCell();

    expect(await screen.findByText('Nenhuma linha com os filtros atuais')).toBeInTheDocument();
    expect(screen.getByText(/Os filtros do dashboard excluíram tudo/)).toBeInTheDocument();

    await userEvent.setup().click(screen.getByRole('button', { name: 'Limpar filtros' }));
    expect(useEditorStore.getState().filterValues).toEqual({});
  });

  it('does not offer "limpar filtros" to an author mid-edit', async () => {
    useEditorStore.setState({ filterValues: { country: 'PT' } });
    renderCell(true);

    expect(await screen.findByText('Nenhuma linha com os filtros atuais')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Limpar filtros' })).not.toBeInTheDocument();
  });

  it('renders the block normally as soon as there are rows', async () => {
    rowCount = 12;
    const { container } = renderCell();

    await waitFor(() => expect(container.querySelector('.tbl, table')).not.toBeNull());
    expect(screen.queryByText('Sem dados')).not.toBeInTheDocument();
  });
});
