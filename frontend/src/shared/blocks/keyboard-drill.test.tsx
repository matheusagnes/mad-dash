import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { DataTable } from './DataTable';
import { PivotTable } from './PivotTable';
import { setBlockLocale } from './format';
import type { PivotBlock, TableBlock } from './types';

afterEach(() => setBlockLocale('pt-BR'));

it('drills grouped rows by their original index using Enter and Space; totals remain plain cells', async () => {
  setBlockLocale('en');
  const user = userEvent.setup();
  const hit = vi.fn();
  const block: TableBlock = {
    type: 'table',
    title: 'Sales',
    columns: [
      { key: 'country', label: 'Country' },
      { key: 'client', label: 'Client' },
      { key: 'amount', label: 'Amount' },
    ],
    groupBy: 'country',
    totals: ['amount'],
    rows: [
      { country: 'BR', client: 'Ana', amount: 10 },
      { country: 'AR', client: 'Lu', amount: 30 },
      { country: 'BR', client: 'Ivo', amount: 20 },
    ],
  };
  render(<DataTable block={block} onRowClick={hit} />);
  const buttons = screen.getAllByRole('button', { name: /^Explore data:/ });
  expect(buttons).toHaveLength(3);
  expect(buttons[1]).toHaveAccessibleName('Explore data: BR · Client · Ivo · row 3');
  buttons[1].focus();
  await user.keyboard('{Enter}');
  expect(hit).toHaveBeenLastCalledWith(2, 'client');
  buttons[2].focus();
  await user.keyboard(' ');
  expect(hit).toHaveBeenLastCalledWith(1, 'client');
  expect(hit).toHaveBeenCalledTimes(2);
  expect(screen.getByText('Total').closest('tr')?.querySelector('button')).toBeNull();
});

it('keeps a first-column link separate from its keyboard drill control and omits controls without handlers', async () => {
  const user = userEvent.setup();
  const hit = vi.fn();
  const block: TableBlock = {
    type: 'table',
    columns: [{ key: 'site', label: 'Site', format: { kind: 'url' } }],
    rows: [{ site: 'https://example.test' }],
  };
  const view = render(<DataTable block={block} onRowClick={hit} />);
  const link = screen.getByRole('link');
  expect(link.closest('button')).toBeNull();
  await user.click(link);
  expect(hit).not.toHaveBeenCalled();
  await user.tab();
  expect(screen.getByRole('button', { name: /^Explorar dados:/ })).toHaveFocus();
  await user.keyboard('{Enter}');
  expect(hit).toHaveBeenCalledExactlyOnceWith(0, 'site');
  view.rerender(<DataTable block={block} />);
  expect(screen.queryByRole('button')).toBeNull();
  expect(screen.getByRole('link')).toHaveAttribute('href', 'https://example.test');
});

it('keeps pivot cell/subtotal paths and measure values while totals remain noninteractive', async () => {
  setBlockLocale('en');
  const user = userEvent.setup();
  const hit = vi.fn();
  const block: PivotBlock = {
    type: 'pivot',
    rowFields: ['Country', 'Status'],
    colFields: ['Year'],
    rowHeaders: [
      ['BR', 'paid'],
      ['BR', 'pending'],
    ],
    colHeaders: [['2026']],
    measures: [{ key: 'avg', label: 'Average' }],
    cells: [[10], [null]],
    rowSubtotals: [{ path: ['BR'], cells: [10], total: [10] }],
    colTotals: [10],
    grandTotal: [10],
  };
  const view = render(<PivotTable block={block} onCellClick={hit} />);
  const cell = screen.getByRole('button', {
    name: 'Explore data: BR · paid · 2026 · Average · 10',
  });
  cell.focus();
  await user.keyboard('{Enter}');
  expect(hit).toHaveBeenLastCalledWith({
    rowPath: ['BR', 'paid'],
    colPath: ['2026'],
    measure: 'avg',
    value: 10,
  });
  const empty = screen.getByRole('button', { name: 'Explore data: BR · pending · 2026 · Average' });
  empty.focus();
  await user.keyboard(' ');
  expect(hit).toHaveBeenLastCalledWith({
    rowPath: ['BR', 'pending'],
    colPath: ['2026'],
    measure: 'avg',
    value: null,
  });
  const subtotal = screen.getByRole('button', { name: 'Explore data: BR · 2026 · Average · 10' });
  subtotal.focus();
  await user.keyboard('{Enter}');
  expect(hit).toHaveBeenLastCalledWith({
    rowPath: ['BR'],
    colPath: ['2026'],
    measure: 'avg',
    value: 10,
  });
  expect(hit).toHaveBeenCalledTimes(3);
  expect(view.container.querySelector('tfoot button')).toBeNull();
  expect(within(cell.closest('tr')!).getAllByRole('cell').length).toBeGreaterThan(0);
  view.rerender(<PivotTable block={block} />);
  // Its groups can still be closed.
  expect(screen.queryByRole('button', { name: /Explore data/ })).toBeNull();
});
