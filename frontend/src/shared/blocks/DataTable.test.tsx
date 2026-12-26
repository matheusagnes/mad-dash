import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DataTable } from './DataTable';
import { setBlockLocale } from './format';
import type { TableBlock } from './types';

afterEach(() => setBlockLocale('pt-BR'));

const norm = (s: string | null) => (s ?? '').replace(/\p{White_Space}+/gu, ' ');

function table(overrides: Partial<TableBlock> = {}): TableBlock {
  return {
    type: 'table',
    columns: [
      { key: 'customer', label: 'Cliente' },
      { key: 'revenue', label: 'Receita', align: 'right' },
    ],
    rows: [{ customer: 'ACME', revenue: 1234.5 }],
    ...overrides,
  } as TableBlock;
}

function renderTable(block: TableBlock, onRowClick?: (i: number) => void) {
  return render(
    <div className="md-blocks">
      <DataTable block={block} onRowClick={onRowClick} />
    </div>,
  );
}

describe('DataTable — number formatting', () => {
  it('formats a plain numeric cell with the legacy default', () => {
    renderTable(table());
    expect(screen.getByText('1.234,50')).toBeInTheDocument();
  });

  it('formats a currency column with its descriptor', () => {
    renderTable(
      table({
        columns: [
          { key: 'customer', label: 'Cliente' },
          { key: 'revenue', label: 'Receita', align: 'right', format: { kind: 'currency', currency: 'BRL' } },
        ],
      }),
    );

    expect(norm(screen.getByText(/R\$/).textContent)).toBe('R$ 1.234,50');
  });

  it('formats a percent column as a ratio', () => {
    renderTable(
      table({
        columns: [{ key: 'rate', label: 'Taxa', format: { kind: 'percent' } }],
        rows: [{ rate: 0.42 }],
      }),
    );

    expect(screen.getByText('42%')).toBeInTheDocument();
  });

  it('formats the totals row with the SAME descriptor as the body', () => {
    // A total that disagreed with the cells above it would read as a bug.
    renderTable(
      table({
        columns: [
          { key: 'customer', label: 'Cliente' },
          { key: 'revenue', label: 'Receita', format: { kind: 'currency', currency: 'BRL' } },
        ],
        rows: [{ customer: 'ACME', revenue: 100 }, { customer: 'Globex', revenue: 50 }],
        totals: ['revenue'],
      }),
    );

    expect(norm(screen.getByText(/R\$ 150/).textContent)).toContain('R$ 150,00');
  });

  it('re-formats in the host locale', () => {
    setBlockLocale('en');
    renderTable(table());
    expect(screen.getByText('1,234.50')).toBeInTheDocument();
  });
});

describe('DataTable — link cells', () => {
  it('renders an http(s) url column as a safe anchor', () => {
    renderTable(
      table({
        columns: [{ key: 'site', label: 'Site', format: { kind: 'url' } }],
        rows: [{ site: 'https://acme.test' }],
      }),
    );

    const link = screen.getByRole('link', { name: 'https://acme.test' });
    expect(link).toHaveAttribute('href', 'https://acme.test');
    expect(link).toHaveAttribute('target', '_blank');
    // Reverse-tabnabbing defense — both tokens required.
    expect(link.getAttribute('rel')).toContain('noopener');
    expect(link.getAttribute('rel')).toContain('noreferrer');
  });

  it('renders an email column as a mailto anchor without target', () => {
    renderTable(
      table({
        columns: [{ key: 'email', label: 'E-mail', format: { kind: 'email' } }],
        rows: [{ email: 'ana@acme.test' }],
      }),
    );

    const link = screen.getByRole('link', { name: 'ana@acme.test' });
    expect(link).toHaveAttribute('href', 'mailto:ana@acme.test');
    expect(link).not.toHaveAttribute('target');
  });

  it('REFUSES a javascript: url — the value degrades to plain text', () => {
    renderTable(
      table({
        columns: [{ key: 'site', label: 'Site', format: { kind: 'url' } }],
        rows: [{ site: 'javascript:alert(1)' }],
      }),
    );

    // Visible as text, but never clickable.
    expect(screen.getByText('javascript:alert(1)')).toBeInTheDocument();
    expect(screen.queryByRole('link')).toBeNull();
  });

  it('refuses data: and protocol-relative urls too', () => {
    for (const value of ['data:text/html,<script>alert(1)</script>', '//evil.test/x']) {
      const { unmount } = renderTable(
        table({
          columns: [{ key: 'site', label: 'Site', format: { kind: 'url' } }],
          rows: [{ site: value }],
        }),
      );
      expect(screen.queryByRole('link')).toBeNull();
      unmount();
    }
  });

  it('degrades a malformed email to plain text', () => {
    renderTable(
      table({
        columns: [{ key: 'email', label: 'E-mail', format: { kind: 'email' } }],
        rows: [{ email: 'a@b.test,c@d.test' }],
      }),
    );

    expect(screen.queryByRole('link')).toBeNull();
    expect(screen.getByText('a@b.test,c@d.test')).toBeInTheDocument();
  });

  it('does not fire the row drill-down when the link is clicked', async () => {
    // The row is clickable for drill-down; following a link must not also drill.
    const onRowClick = vi.fn();
    renderTable(
      table({
        columns: [{ key: 'site', label: 'Site', format: { kind: 'url' } }],
        rows: [{ site: 'https://acme.test' }],
      }),
      onRowClick,
    );

    await userEvent.click(screen.getByRole('link'));
    expect(onRowClick).not.toHaveBeenCalled();

    // …but the row itself still drills.
    await userEvent.click(screen.getByRole('link').closest('td')!);
    expect(onRowClick).toHaveBeenCalledWith(0, 'site');
  });

  it('leaves a column without a link intent as plain text', () => {
    renderTable(
      table({
        columns: [{ key: 'site', label: 'Site' }],
        rows: [{ site: 'https://acme.test' }],
      }),
    );

    expect(screen.queryByRole('link')).toBeNull();
  });

  it('adds up sales, and takes the total of an average from the server or leaves it blank', () => {
    const block = table({
      columns: [
        { key: 'region', label: 'Region' },
        { key: 'city', label: 'City' },
        { key: 'sales', label: 'Sales', format: { kind: 'number' } },
        { key: 'ticket', label: 'Ticket', format: { kind: 'number', noSum: true } },
      ],
      rows: [
        { region: 'S', city: 'a', sales: 10, ticket: 1 },
        { region: 'S', city: 'b', sales: 20, ticket: 5 },
        { region: 'N', city: 'c', sales: 5, ticket: 5 },
        { region: 'N', city: 'd', sales: 5, ticket: 5 },
      ],
      groupBy: 'region',
      totals: ['sales', 'ticket'],
      totalRow: { ticket: 3 },
      subtotalRows: [{ group: 'S', values: { ticket: 2 } }],
    });
    renderTable(block);
    const cells = (name: RegExp) =>
      screen.getAllByRole('row', { name }).map((row) => row.textContent);
    expect(cells(/^Subtotal/)).toEqual(['Subtotal302', 'Subtotal10']);
    expect(cells(/^Total/)).toEqual(['Total403']);
  });

  it('shows the dates of a query to the reader, and copies the ones of the query', () => {
    const { container } = renderTable(
      table({
        columns: [
          { key: 'month', label: 'Month', format: { kind: 'date', date: 'month' } },
          { key: 'day', label: 'Day', format: { kind: 'date' } },
          { key: 'sales', label: 'Sales', format: { kind: 'number', noSum: true } },
        ],
        rows: [
          { month: '2026-11', day: '2026-12-27', sales: 10 },
          { month: '2026-11', day: '2026-12-28', sales: 5 },
        ],
        groupBy: 'month',
        totals: ['sales'],
        subtotalRows: [{ group: '2026-11', values: { sales: 12 } }],
      }),
    );
    expect(container.querySelector('.tbl-group')).toHaveTextContent('nov 2026');
    expect(screen.getByRole('row', { name: /^Subtotal/ })).toHaveTextContent('12');
    const day = screen.getByRole('cell', { name: '27/12/2026' });
    expect(day).toHaveAttribute('data-label', '2026-12-27');
  });
});
