import { fireEvent, render as draw, screen, within } from '@testing-library/react';
import type { ReactElement } from 'react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createInstance } from 'i18next';
import { I18nextProvider, initReactI18next } from 'react-i18next';
import { DataTable } from '../blocks/DataTable';
import { setBlockLocale } from '../blocks/format';
import type { TableBlock } from '../blocks/types';
import { addTableTexts } from './texts';
import { asHtml, asText } from './copy';
import { filtered, type Reading, sortedNext, sortsOf, type TableReader, turned } from './reading';

const i18n = createInstance();
void i18n.use(initReactI18next).init({ lng: 'en', resources: {} });
addTableTexts(i18n);
const render = (ui: ReactElement) =>
  draw(ui, { wrapper: (props) => <I18nextProvider i18n={i18n} {...props} /> });

const block: TableBlock = {
  type: 'table',
  columns: [
    { key: 'customer', label: 'Customer' },
    {
      key: 'revenue',
      label: 'Revenue',
      align: 'right',
      format: { kind: 'currency', currency: 'BRL' },
    },
    { key: 'tags', label: 'Tags' },
  ],
  rows: [
    { customer: 'ACME', revenue: 1234.5, tags: '[]' },
    { customer: '=1+1', revenue: 10, tags: '[]' },
  ],
  totals: ['revenue'],
};

function reader(over: Partial<TableReader> = {}): TableReader {
  return {
    reading: {},
    meta: {
      page: 1,
      size: 2,
      more: true,
      rows: null,
      columns: [
        { key: 'customer', type: 'string' },
        { key: 'revenue', type: 'number' },
        { key: 'tags', type: '' },
      ],
    },
    busy: false,
    zone: null,
    onRead: vi.fn(),
    summarize: vi.fn().mockResolvedValue({
      rows: 50_000,
      filled: 49_990,
      distinct: 7,
      min: 1,
      max: 9,
      sum: 100.5,
      average: 2.5,
    }),
    ...over,
  };
}

afterEach(() => {
  setBlockLocale('pt-BR');
  window.getSelection()?.removeAllRanges();
});

describe('reading a table', () => {
  it('goes up, down and back to its own order, from the first page', () => {
    const third: Reading = { page: 3, size: 10 };
    const up = sortedNext(third, 'a');
    expect(up).toEqual({ size: 10, sort: { column: 'a', dir: 'asc' } });
    const down = sortedNext(up, 'a');
    expect(down.sort).toEqual({ column: 'a', dir: 'desc' });
    expect(sortedNext(down, 'a')).toEqual({ size: 10 });
    expect(sortedNext(down, 'b').sort).toEqual({ column: 'b', dir: 'asc' });
  });

  it('has one condition for each column', () => {
    const one = filtered({ page: 2 }, 'a', { column: 'a', op: '=', value: 1 });
    const two = filtered(one, 'b', { column: 'b', op: 'is_null' });
    const changed = filtered(two, 'a', { column: 'a', op: '>', value: 5 });
    expect(changed.where).toEqual([
      { column: 'b', op: 'is_null' },
      { column: 'a', op: '>', value: 5 },
    ]);
    expect(filtered(one, 'a', undefined)).toEqual({});
    expect(turned({ page: 2 }, 1)).toEqual({});
  });

  it('gives the order of the tables, and not of what a click opened', () => {
    const sort = { column: 'a', dir: 'asc' as const };
    expect(
      sortsOf({
        sorted: { reading: { page: 2, sort } },
        plain: { reading: { page: 2 } },
        untouched: {},
        clicked: { reading: { path: [{ at: { '@0': 'x' } }], sort } },
      }),
    ).toEqual({ sorted: sort });
  });
});

describe('a table that is read by pages', () => {
  it('asks the server for another order and another page', async () => {
    const table = reader();
    render(<DataTable block={block} reader={table} />);
    await userEvent.click(screen.getByRole('button', { name: 'Revenue' }));
    expect(table.onRead).toHaveBeenLastCalledWith({ sort: { column: 'revenue', dir: 'asc' } });
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(table.onRead).toHaveBeenLastCalledWith({ page: 2 });
    expect(screen.getByRole('button', { name: 'Previous page' })).toBeDisabled();
    expect(screen.getByText('Rows 1 to 2')).toBeInTheDocument();
    // The database cannot compare lists.
    expect(screen.queryByRole('button', { name: 'Tags' })).toBeNull();
  });

  it('says the order to a screen reader, and the total when it is known', () => {
    const table = reader({ reading: { sort: { column: 'revenue', dir: 'desc' } } });
    table.meta = { ...table.meta!, page: 2, rows: 50_000 };
    render(<DataTable block={block} reader={table} />);
    expect(screen.getByRole('columnheader', { name: /Revenue/ })).toHaveAttribute(
      'aria-sort',
      'descending',
    );
    expect(screen.getByText('Rows 3 to 4 of 50.000')).toBeInTheDocument();
  });

  it('never shows the sum of one page as the total', () => {
    const { rerender } = render(<DataTable block={block} reader={reader()} />);
    expect(screen.queryByText('Total')).toBeNull();
    rerender(<DataTable block={{ ...block, sums: { revenue: 99_999 } }} reader={reader()} />);
    expect(screen.getByText('Total').closest('tr')).toHaveTextContent('99.999,00');
  });

  it('filters a column and sums it up in its menu', async () => {
    const table = reader();
    render(<DataTable block={block} reader={table} />);
    const opener = screen.getByRole('button', { name: 'Options of the column Revenue' });
    await userEvent.click(opener);
    const menu = screen.getByRole('dialog');
    expect(await within(menu).findByText('50.000')).toBeInTheDocument();
    expect(within(menu).getByText('10')).toBeInTheDocument(); // empty ones
    expect(table.summarize).toHaveBeenCalledWith('revenue');

    await userEvent.selectOptions(within(menu).getByLabelText('Filter'), '>');
    expect(within(menu).getByRole('button', { name: 'Apply' })).toBeDisabled();
    await userEvent.type(within(menu).getByLabelText('Value'), '10,5{Enter}');
    expect(table.onRead).toHaveBeenCalledWith({
      where: [{ column: 'revenue', op: '>', value: 10.5 }],
    });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(opener).toHaveFocus();
  });

  it('closes the menu with Escape, and says when the summary failed', async () => {
    render(
      <DataTable block={block} reader={reader({ summarize: () => Promise.reject(new Error()) })} />,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Options of the column Customer' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('could not be calculated');
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('keeps the way out when the filters leave no row', async () => {
    const table = reader({ reading: { where: [{ column: 'customer', op: '=', value: 'x' }] } });
    table.meta = { ...table.meta!, more: false, rows: 0 };
    render(<DataTable block={{ ...block, rows: [] }} reader={table} />);
    expect(screen.getByText('No rows with these filters.')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Clear the filters of the columns' }));
    expect(table.onRead).toHaveBeenCalledWith({});
  });
});

describe('copying to a spreadsheet', () => {
  const copied = (over: Partial<TableBlock> = {}, select?: (table: HTMLTableElement) => void) => {
    render(<DataTable block={{ ...block, ...over }} />);
    select?.(screen.getByRole('table'));
    const data: Record<string, string> = {};
    const setData = (type: string, value: string) => (data[type] = value);
    const wasDefault = fireEvent.copy(screen.getByRole('region'), { clipboardData: { setData } });
    return { data, wasDefault };
  };

  it('copies the whole table with numbers that are numbers', () => {
    const { data } = copied();
    expect(data['text/plain']).toBe(
      "Customer\tRevenue\tTags\r\nACME\t1234,5\t[]\r\n'=1+1\t10\t[]\r\nTotal\t1244,5\t",
    );
    expect(data['text/html']).toContain('x:num="1234.5"');
    expect(data['text/html']).not.toContain('R$');
  });

  it('writes the decimals of the language of the page', () => {
    setBlockLocale('en');
    expect(asText([[{ text: '', number: 1234567.891 }]])).toBe('1234567.891');
  });

  it('keeps a value in its column when the first row is selected in part', () => {
    const { data } = copied({ totals: undefined }, (table) => {
      const range = document.createRange();
      range.setStartBefore(table.rows[1].cells[1]);
      range.setEndAfter(table.rows[2].cells[1]);
      window.getSelection()?.addRange(range);
    });
    expect(data['text/plain']).toBe("\t1234,5\t[]\r\n'=1+1\t10\t");
  });

  it('leaves a part of a text to the browser', () => {
    const { data, wasDefault } = copied({}, (table) => {
      const text = table.rows[1].cells[0].firstChild!;
      const range = document.createRange();
      range.setStart(text, 0);
      range.setEnd(text, 2);
      window.getSelection()?.addRange(range);
    });
    expect(wasDefault).toBe(true);
    expect(data).toEqual({});
  });

  it('keeps rows and markup of a text inside its cell', () => {
    expect(asText([[{ text: 'a\nb\tc' }, { text: '-5' }]])).toBe('a b c\t-5');
    expect(asHtml([[{ text: '<b>x</b>' }]])).toContain('&lt;b&gt;x&lt;/b&gt;');
  });
});
