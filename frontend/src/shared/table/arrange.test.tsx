import { fireEvent, render as draw, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createInstance } from 'i18next';
import type { ReactElement } from 'react';
import { I18nextProvider, initReactI18next } from 'react-i18next';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DataTable } from '../blocks/DataTable';
import { setBlockLocale } from '../blocks/format';
import { buildPivotModel, groupKey } from '../blocks/pivot-model';
import { PivotTable } from '../blocks/PivotTable';
import type { PivotBlock, TableBlock } from '../blocks/types';
import { measured } from './pivot-view';
import { backTo, carried, opened, type TableReader } from './reading';
import { addTableTexts } from './texts';
import { arranged, moved, rememberViews, visible } from './view';

const i18n = createInstance();
void i18n.use(initReactI18next).init({ lng: 'en', resources: {} });
addTableTexts(i18n);
const render = (ui: ReactElement) =>
  draw(ui, { wrapper: (props) => <I18nextProvider i18n={i18n} {...props} /> });

let cards = 0;
function reader(over: Partial<TableReader> = {}): TableReader {
  return {
    widget: `card ${++cards}`,
    reading: {},
    meta: {
      page: 2,
      size: 2,
      more: true,
      rows: 9,
      columns: ['name', 'city', 'total'].map((key) => ({ key, type: 'string' as const })),
    },
    busy: false,
    zone: null,
    onRead: vi.fn(),
    summarize: vi.fn(),
    ...over,
  };
}

const block: TableBlock = {
  type: 'table',
  columns: [
    { key: 'name', label: 'Name' },
    { key: 'city', label: 'City' },
    { key: 'total', label: 'Total' },
  ],
  rows: [
    { name: 'Ana', city: 'Recife', total: 10 },
    { name: 'Bia', city: 'Manaus', total: 20 },
  ],
};
const headers = () =>
  screen.getAllByRole('columnheader').map((header) => header.dataset.label ?? header.textContent);

const pivot: PivotBlock = {
  type: 'pivot',
  rowFields: ['Country', 'City'],
  colFields: ['Year'],
  rowHeaders: [
    ['BR', 'Recife'],
    ['BR', 'Manaus'],
    ['PT', 'Porto'],
  ],
  colHeaders: [['2026']],
  measures: [
    { key: 'sales', label: 'Sales' },
    { key: 'orders', label: 'Orders' },
  ],
  cells: [
    [10, 1],
    [20, 2],
    [30, 3],
  ],
  rowSubtotals: [{ path: ['BR'], cells: [30, 3] }],
  colTotals: [60, 6],
};

beforeEach(() => {
  setBlockLocale('en');
  localStorage.clear();
});

describe('the columns of a reader', () => {
  const columns = [{ key: 'a' }, { key: 'b' }, { key: 'c' }];

  it('leaves a new column at the end, and always one on the screen', () => {
    expect(arranged(columns, { order: ['c', 'gone', 'a'] }).map(({ key }) => key)).toEqual([
      'c',
      'a',
      'b',
    ]);
    expect(visible(columns, { hidden: ['a', 'b', 'c'] })).toEqual([{ key: 'a' }]);
  });

  it('moves a column over the ones that are not on the screen', () => {
    expect(moved(columns, { hidden: ['b'] }, 'a', 1).order).toEqual(['b', 'c', 'a']);
    expect(moved(columns, { hidden: ['b'] }, 'c', -1).order).toEqual(['c', 'a', 'b']);
    expect(moved(columns, {}, 'a', -1)).toEqual({});
  });

  it('hides and moves with the keyboard, and goes back to the original', async () => {
    const user = userEvent.setup();
    rememberViews(localStorage);
    const own = reader();
    const { unmount } = render(<DataTable block={block} reader={own} />);
    await user.click(screen.getByRole('button', { name: 'Columns of the table' }));
    const list = screen.getByRole('dialog', { name: 'Columns of the table' });
    await user.click(within(list).getByRole('checkbox', { name: 'City' }));
    await user.click(within(list).getByRole('button', { name: 'Move Name after' }));
    expect(headers()).toEqual(['Total', 'Name']);
    // Nobody asked the server for anything, and the choice is there the next time.
    expect(own.onRead).not.toHaveBeenCalled();
    unmount();
    expect(localStorage).toHaveLength(1);

    render(<DataTable block={block} reader={own} />);
    expect(headers()).toEqual(['Total', 'Name']);
    await user.click(screen.getByRole('button', { name: 'Columns of the table' }));
    await user.click(screen.getByRole('button', { name: 'Back to the original' }));
    expect(headers()).toEqual(['Name', 'City', 'Total']);
    expect(localStorage).toHaveLength(0);
  });

  it('makes a column wider with the arrows', () => {
    render(<DataTable block={block} reader={reader()} />);
    const edge = screen.getByRole('separator', { name: 'Width of the column City' });
    fireEvent.keyDown(edge, { key: 'ArrowRight' });
    expect(edge).toHaveAttribute('aria-valuenow', '48');
    fireEvent.keyDown(edge, { key: 'Escape' });
    expect(edge).toHaveAttribute('aria-valuetext', 'automatic');
  });

  it('is not about what a click opened', () => {
    render(<DataTable block={block} reader={reader({ reading: { path: [] } })} />);
    expect(screen.queryByRole('button', { name: 'Columns of the table' })).toBeNull();
  });
});

describe('the layout of the author', () => {
  it('numbers the rows from the first one of the table, and they are not copied', () => {
    const { container } = render(
      <DataTable block={{ ...block, grid: { numbers: true, stripes: true } }} reader={reader()} />,
    );
    expect([...container.querySelectorAll('tbody .tbl-n')].map((n) => n.textContent)).toEqual([
      '3',
      '4',
    ]);
    expect(container.querySelectorAll('.tbl-odd')).toHaveLength(1);
    const written: Record<string, string> = {};
    fireEvent.copy(screen.getByRole('region'), {
      clipboardData: { setData: (type: string, text: string) => (written[type] = text) },
    });
    expect(written['text/plain'].split('\r\n')[1]).toBe('Ana\tRecife\t10');
  });

  it('shows each row as a card, and the reader may go back to the table', async () => {
    render(<DataTable block={{ ...block, grid: { list: true } }} reader={reader()} />);
    expect(screen.getByRole('table')).toHaveClass('tbl-list');
    expect(screen.getByRole('cell', { name: 'Recife' })).toHaveAttribute('data-name', 'City');
    await userEvent.click(screen.getByRole('button', { name: 'Show as a list' }));
    expect(screen.getByRole('table')).not.toHaveClass('tbl-list');
  });

  it('draws pictures that come over https, and links to the others', () => {
    const pictures: TableBlock = {
      type: 'table',
      columns: [{ key: 'photo', label: 'Photo', format: { kind: 'image' } }],
      rows: [
        { photo: 'https://cdn.example.com/1.png' },
        { photo: 'http://example.com/2.png' },
        { photo: 'javascript:alert(1)' },
        { photo: '<img src=x onerror=alert(1)>' },
      ],
    };
    const { container } = render(<DataTable block={pictures} />);
    const picture = container.querySelector('img')!;
    expect(container.querySelectorAll('img')).toHaveLength(1);
    expect(picture).toHaveAttribute('referrerpolicy', 'no-referrer');
    expect(screen.getAllByRole('link')).toHaveLength(1);
    // The browser refuses a site that is not allowed.
    fireEvent.error(picture);
    expect(screen.getAllByRole('link')).toHaveLength(2);
  });
});

describe('one record', () => {
  it('has every column that came, and goes on to the next page', async () => {
    const user = userEvent.setup();
    const own = reader();
    render(<DataTable block={block} reader={own} />);
    await user.click(screen.getByRole('button', { name: 'Open record 4' }));
    expect(screen.getByText('Record 4 of 9')).toBeInTheDocument();
    await user.keyboard('{ArrowLeft}');
    expect(screen.getByText('Record 3 of 9')).toBeInTheDocument();
    await user.keyboard('{ArrowRight}{ArrowRight}');
    expect(own.onRead).toHaveBeenCalledWith({ page: 3 });
    await user.keyboard('{Escape}');
    expect(screen.queryByText(/Record \d of 9/)).toBeNull();
  });

  it('opens in a table whose rows do something else', async () => {
    const user = userEvent.setup();
    const onRowClick = vi.fn();
    render(<DataTable block={block} reader={reader()} onRowClick={onRowClick} />);
    await user.click(screen.getByRole('button', { name: 'Open record 4' }));
    expect(screen.getByText('Record 4 of 9')).toBeInTheDocument();
    expect(onRowClick).not.toHaveBeenCalled();
  });
});

describe('the pivot of a reader', () => {
  it('closes a group into its subtotal, and into nothing when there is none', () => {
    const { bodyRows } = buildPivotModel(pivot, new Set([groupKey(['BR']), groupKey(['PT'])]));
    expect(bodyRows).toHaveLength(2);
    expect(bodyRows[0].cells[0]).toMatchObject({ text: 'BR', colSpan: 2, isOpen: false });
    expect(bodyRows[0].cells.slice(1).map((cell) => cell.value)).toEqual([30, 3]);
    expect(bodyRows[1].cells.slice(1).map((cell) => cell.value)).toEqual([null, null]);
  });

  it('keeps the outer groups around a closed one', () => {
    const deep: PivotBlock = {
      ...pivot,
      rowFields: ['A', 'B', 'C'],
      rowHeaders: [
        ['1', 'x', 'p'],
        ['1', 'x', 'q'],
        ['1', 'y', 'p'],
      ],
      rowSubtotals: [
        { path: ['1', 'x'], cells: [30, 3] },
        { path: ['1'], cells: [60, 6] },
      ],
    };
    const { bodyRows } = buildPivotModel(deep, new Set([groupKey(['1', 'x'])]));
    expect(bodyRows.map(({ cells }) => cells.map((cell) => cell.text ?? cell.value))).toEqual([
      ['1', 'x', 30, 3],
      ['y', 'p', 30, 3],
      ['1 — Total', 60, 6],
    ]);
    expect(bodyRows[0].cells[0].rowSpan).toBe(2);
  });

  it('has only the numbers that were chosen, in every total', () => {
    const one = measured(pivot, { hidden: ['sales'] });
    expect(one.cells).toEqual([[1], [2], [3]]);
    expect(one.colTotals).toEqual([6]);
    expect(one.rowSubtotals?.[0].cells).toEqual([3]);
    expect(measured(pivot, {})).toBe(pivot);
  });

  it('asks the server for its fields in other places', async () => {
    const user = userEvent.setup();
    const own = reader({ meta: undefined });
    render(<PivotTable block={pivot} reader={own} />);
    await user.click(screen.getByRole('button', { name: 'Rearrange' }));
    await user.click(screen.getByRole('button', { name: 'Move City to the columns' }));
    await user.click(screen.getByRole('button', { name: 'Swap rows and columns' }));
    await user.click(screen.getByRole('button', { name: 'Apply' }));
    expect(own.onRead).toHaveBeenCalledWith({ pivot: { rows: [2, 1], cols: [0] } });
  });

  it('stays as it is through the clicks and other filters', () => {
    const order = { rows: [1], cols: [0] };
    const deeper = opened({ pivot: order }, { at: {} });
    expect(deeper).toEqual({ pivot: order, path: [{ at: {} }] });
    expect(backTo(deeper, 0)).toEqual({ pivot: order });
    expect(carried(deeper)).toEqual({ pivot: order });
  });
});
