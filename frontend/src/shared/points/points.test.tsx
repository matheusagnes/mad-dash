import { render as draw, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createInstance } from 'i18next';
import type { ComponentProps, ReactElement } from 'react';
import { I18nextProvider, initReactI18next } from 'react-i18next';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { validateBlock } from '../blocks/contract/validate';
import { setBlockLocale } from '../blocks/format';
import type { Block, PivotBlock, TableBlock } from '../blocks/types';
import type { FilterLike } from '../filters/filters';
import { backTo, carried, opened, written } from '../table/reading';
import { addTableTexts } from '../table/texts';
import { PointedBlock } from './PointedBlock';
import { PointPath } from './PointPath';
import {
  filtersOf,
  hasMenu,
  listed,
  pointOf,
  pointsOf,
  type PointsMeta,
  type Target,
} from './points';
import { addPointTexts } from './texts';

const i18n = createInstance();
void i18n.use(initReactI18next).init({ lng: 'en', resources: {} });
addTableTexts(i18n);
addPointTexts(i18n);
const render = (ui: ReactElement) =>
  draw(ui, { wrapper: (props) => <I18nextProvider i18n={i18n} {...props} /> });

beforeAll(() => setBlockLocale('en'));
afterAll(() => setBlockLocale('pt-BR'));

const points: PointsMeta = {
  groups: [{ filter: 'uf' }],
  parts: true,
  metrics: ['revenue', 'ticket'],
  records: [{ metric: 'revenue', label: 'Revenue' }],
  by: [
    { field: 'product', label: 'Product' },
    { field: 'day', bucket: 'month', label: 'Day' },
  ],
};
const table: TableBlock = {
  type: 'table',
  columns: [
    { key: 'state', label: 'State' },
    { key: 'revenue', label: 'Revenue' },
    { key: 'ticket', label: 'Ticket' },
  ],
  rows: [
    { state: 'SP', revenue: 10, ticket: 5 },
    { state: '', revenue: 2, ticket: 1 },
  ],
  k: [{ '@0': 'SP' }, { '@0': null }],
};
const filters: FilterLike[] = [{ key: 'uf', label: 'State', type: 'text' }];

describe('the point that was clicked', () => {
  it('has the metric of the column, and only one that the card shows', () => {
    const at = (column: string) => pointOf(table, { kind: 'row', index: 0, column }, points)?.at;
    expect(at('revenue')).toEqual({ '@0': 'SP', '#': 'revenue' });
    expect(at('state')).toEqual({ '@0': 'SP' });
    expect(pointOf(table, { kind: 'row', index: 1, column: 'state' }, points)).toEqual({
      at: { '@0': null },
      label: '—',
    });
  });

  it('puts the label and the series of a chart together', () => {
    const chart = validateBlock({
      type: 'bars',
      categories: ['2026-01-01', '2026-02-01'],
      labelFormat: { kind: 'date', dateStyle: 'month_year' },
      series: [
        { name: 'SP', values: [1, 2], k: { '@1': 'SP', '#': 'revenue' } },
        { name: 'RJ', values: [3, 4], k: { '@1': 'RJ', '#': 'revenue' } },
      ],
      k: [{ '@0': '2026-01-01' }, { '@0': '2026-02-01' }],
    })!;
    const two = { ...points, groups: [{}, {}] };
    const point = pointOf(chart, { kind: 'item', index: 1, series: 1 }, two)!;
    expect(point.at).toEqual({ '@0': '2026-02-01', '@1': 'RJ', '#': 'revenue' });
    expect(point.label).toMatch(/2026 · RJ$/);
    // A line of the total has no series, so it is of the whole label, when there may be one.
    expect(pointOf(chart, { kind: 'item', index: 1, series: 9 }, two)!.at).toEqual({
      '@0': '2026-02-01',
    });
    expect(
      pointOf(chart, { kind: 'item', index: 1, series: 9 }, { ...two, parts: false }),
    ).toBeNull();
    expect(listed(chart, two)).toHaveLength(4);
  });

  it('reads the headers of a pivot by their place', () => {
    const pivot: PivotBlock = {
      type: 'pivot',
      rowFields: ['State', 'Product'],
      colFields: ['Year'],
      rowHeaders: [['SP', '∅']],
      colHeaders: [['2026']],
      measures: [{ key: 'revenue', label: 'Revenue' }],
      cells: [[1]],
    };
    const three = { ...points, groups: [{}, {}, {}] };
    const cell: Target = {
      kind: 'cell',
      rowPath: ['SP', '∅'],
      colPath: ['2026'],
      measure: 'revenue',
    };
    expect(pointOf(pivot, cell, three)?.at).toEqual({
      '@0': 'SP',
      '@1': null,
      '@2': '2026',
      '#': 'revenue',
    });
    expect(pointOf(pivot, { ...cell, rowPath: ['SP'] }, three)?.at).not.toHaveProperty('@1');
  });

  it('is none without what tells the points apart', () => {
    const chart: Block = { type: 'bar', data: [{ label: 'SP', value: 1 }] };
    expect(pointOf(chart, { kind: 'item', index: 0 }, points)).toBeNull();
    expect(pointsOf({})).toBeNull();
    expect(hasMenu(chart, { points: { groups: [{}] } })).toBe(false);
  });
});

describe('the filters of a point', () => {
  const of = (bucket: string | undefined, def: Partial<FilterLike>, value: string) =>
    filtersOf({ at: { '@0': value }, label: '' }, { groups: [{ filter: 'f', bucket }] }, [
      { key: 'f', label: 'F', type: 'date_range', ...def },
    ]).f;

  it('has all the days of a period', () => {
    expect(of('month', {}, '2028-02-01')).toBe('2028-02-01..2028-02-29');
    expect(of('quarter', {}, '2026-10-01')).toBe('2026-10-01..2026-12-31');
    expect(of('week', {}, '2026-12-28')).toBe('2026-12-28..2027-01-03');
    expect(of(undefined, {}, '2026-05-06')).toBe('2026-05-06..2026-05-06');
  });

  it('does not write a value with a comma in a list', () => {
    expect(of(undefined, { type: 'select', multiple: true }, 'a,b')).toBeUndefined();
    expect(of(undefined, { type: 'select' }, 'a,b')).toBe('a,b');
  });
});

describe('the way that somebody went', () => {
  const one = { at: { '@0': 'SP' }, by: { field: 'product' }, title: 'SP · by Product' };

  it('leaves the order of another table, and the names, out', () => {
    const reading = opened({ page: 3, sort: { column: 'state', dir: 'asc' } }, one);
    expect(reading).toEqual({ path: [one] });
    expect(written(reading)).toBe('{"path":[{"at":{"@0":"SP"},"by":{"field":"product"}}]}');
    expect(backTo(opened(reading, one), 1)).toEqual(reading);
    expect(backTo(reading, 0)).toEqual({});
  });

  it('ends with other filters', () => {
    expect(carried({ path: [one], page: 2 })).toEqual({});
    expect(carried({ page: 2, size: 5 })).toEqual({ size: 5 });
  });

  it('is a list of ways back', async () => {
    const onRead = vi.fn();
    const reading = { path: [one, { ...one, title: 'Pen · records' }] };
    render(<PointPath reading={reading} onRead={onRead} />);
    const nav = screen.getByRole('navigation', { name: 'The way here' });
    expect(within(nav).getByText('Pen · records')).toHaveAttribute('aria-current', 'step');
    await userEvent.click(within(nav).getByRole('button', { name: 'SP · by Product' }));
    expect(onRead).toHaveBeenLastCalledWith({ path: [one] });
    await userEvent.click(within(nav).getByRole('button', { name: 'Start' }));
    expect(onRead).toHaveBeenLastCalledWith({});
  });
});

describe('the menu', () => {
  function show(over: Partial<ComponentProps<typeof PointedBlock>> = {}, meta = points) {
    const onRead = vi.fn();
    const onFilter = vi.fn();
    render(
      <PointedBlock
        block={table}
        meta={{ points: meta }}
        table={{
          reading: {},
          meta: undefined,
          busy: false,
          zone: null,
          onRead,
          summarize: vi.fn(),
        }}
        drill={null}
        filters={filters}
        onFilter={onFilter}
        {...over}
      />,
    );
    return { onRead, onFilter };
  }
  const items = () =>
    within(screen.getByRole('dialog', { hidden: true }))
      .getAllByRole('button', { hidden: true })
      .map((one) => one.textContent);
  const press = (name: string | RegExp) =>
    userEvent.click(screen.getByRole('button', { name, hidden: true }));

  it('names the two sides of a comparison in the language of the reader', async () => {
    const sides: Block = {
      type: 'table',
      columns: [
        { key: 'city', label: 'City' },
        { key: 'the point', label: 'This point (% of its total)' },
        { key: 'the rest', label: 'The rest (% of its total)' },
      ],
      rows: [{ city: 'The rest', 'the point': 0.4, 'the rest': 0.6 }],
    };
    await i18n.changeLanguage('es');
    const rest = { at: { '@0': 'SP' }, rest: { field: 'city' }, title: 'SP' };
    const reader = {
      meta: undefined,
      busy: false,
      zone: null,
      onRead: vi.fn(),
      summarize: vi.fn(),
    };
    show({ block: sides, table: { ...reader, reading: { path: [rest] } } });
    expect(screen.getByText('Este punto (% de su total)')).toBeInTheDocument();
    expect(screen.getByText('El resto (% de su total)')).toBeInTheDocument();
    // This one is a value of the data.
    expect(screen.getByText('The rest')).toBeInTheDocument();
    await i18n.changeLanguage('en');
  });

  it('opens with the keyboard, says only what there is, and closes back to the cell', async () => {
    const { onRead } = show();
    const cell = screen.getByRole('button', { name: /SP/ });
    cell.focus();
    await userEvent.keyboard('{Enter}');
    expect(items()).toEqual([
      'Filter the dashboard by this value',
      'See the records',
      'Break down by…›',
    ]);
    await userEvent.keyboard('{ArrowDown}');
    expect(screen.getByText('See the records').closest('button')).toHaveFocus();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { hidden: true })).toBeNull();
    expect(cell).toHaveFocus();
    expect(onRead).not.toHaveBeenCalled();
  });

  it('asks for the records and for another group', async () => {
    const { onRead, onFilter } = show();
    await userEvent.click(screen.getByText('10'));
    await press('See the records');
    expect(onRead).toHaveBeenLastCalledWith({
      path: [{ at: { '@0': 'SP', '#': 'revenue' }, records: 'revenue', title: 'SP · records' }],
    });
    await userEvent.click(screen.getByText('10'));
    await press(/^Break down by/);
    expect(items()).toEqual(['‹', 'Product', 'Day by month']);
    await press('Day by month');
    expect(onRead).toHaveBeenLastCalledWith({
      path: [
        {
          at: { '@0': 'SP', '#': 'revenue' },
          by: { field: 'day', bucket: 'month' },
          title: 'SP · by Day by month',
        },
      ],
    });
    await userEvent.click(screen.getByText('10'));
    await press('Filter the dashboard by this value');
    expect(onFilter).toHaveBeenCalledExactlyOnceWith({ uf: 'SP' });
  });

  it('has no records of a number that has none', async () => {
    show();
    await userEvent.click(screen.getByText('5'));
    expect(items()).not.toContain('See the records');
  });

  it('goes straight down a level', async () => {
    const { onRead } = show({}, { ...points, level: { field: 'city', label: 'City' } });
    await userEvent.click(screen.getByText('SP'));
    expect(onRead).toHaveBeenCalledExactlyOnceWith({
      path: [{ at: { '@0': 'SP' }, by: { field: 'city' }, title: 'SP · by City' }],
    });
  });

  it('does what the author chose for the card, and for one column', async () => {
    const onNavigate = vi.fn();
    const block: TableBlock = { ...table, k: [{ '@0': 'SP', state: 'SP' }, { '@0': null }] };
    const { onFilter, onRead } = show({
      block,
      onNavigate,
      filters: [{ key: 'state', label: 'State', type: 'text' }],
      drill: {
        mode: 'filter',
        emit: [{ as: 'state' }],
        autoBind: true,
        columns: {
          ticket: {
            mode: 'url',
            emit: [{ as: 'state' }],
            autoBind: false,
            urlTemplate: 'https://a.test/{{state}}',
          },
        },
      },
    });
    await userEvent.click(screen.getByText('10'));
    expect(onFilter).toHaveBeenCalledExactlyOnceWith({ state: 'SP' });
    await userEvent.click(screen.getByText('5'));
    expect(onNavigate).toHaveBeenCalledExactlyOnceWith({
      kind: 'navigate',
      href: 'https://a.test/SP',
      newTab: false,
    });
    expect(onRead).not.toHaveBeenCalled();
  });

  it('offers a visitor nothing that the server did not', async () => {
    show({}, { groups: [{}], parts: true, metrics: ['revenue'] });
    expect(screen.queryByRole('button', { name: /SP/ })).toBeNull();
    await userEvent.click(screen.getByText('10'));
    expect(screen.queryByRole('dialog', { hidden: true })).toBeNull();
  });
});
