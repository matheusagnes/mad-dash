/**
 * The two builder surfaces that carry the fan-out metadata, rendered
 * directly against the store: the cardinality selector + inline warning on
 * the Joins tab, and the key picker on the Tables tab.
 */
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import type { SchemaTable } from '@/features/datasources/types';
import { JoinEditor } from '../components/JoinEditor';
import { TablePicker } from '../components/TablePicker';
import { useModelStore } from '../model-store';
import { makeSchemaTables } from './fixtures';

/** orders(pk id) ← order_items(pk id, fk order_id) — the classic 1:N. */
function schemaTables(): SchemaTable[] {
  return [
    ...makeSchemaTables(),
    {
      name: 'order_items',
      type: 'table',
      rowCount: 500,
      columns: [
        { name: 'id', type: 'int', isPrimary: true, isForeign: false, allowNull: false, references: null },
        {
          name: 'order_id',
          type: 'int',
          isPrimary: false,
          isForeign: true,
          allowNull: false,
          references: { table: 'orders', column: 'id' },
        },
        { name: 'qty', type: 'int', isPrimary: false, isForeign: false, allowNull: false, references: null },
      ],
      indexes: [],
    },
  ];
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useModelStore.getState().init({ dataSourceUlid: 'ds' });
});

describe('JoinEditor cardinality', () => {
  const withJoin = (cardinality?: 'one' | 'many') => {
    useModelStore.getState().commit({
      primary: 'o',
      tables: [
        { alias: 'o', name: 'orders' },
        { alias: 'i', name: 'order_items' },
      ],
      joins: [
        {
          left: 'o',
          right: 'i',
          type: 'left',
          ...(cardinality ? { cardinality } : {}),
          on: [{ left: 'id', right: 'order_id' }],
        },
      ],
    });
  };

  it('pre-selects the introspected suggestion without storing it', () => {
    withJoin();
    render(<JoinEditor schemaTables={schemaTables()} />);

    // order_items.order_id is not unique → the suggestion is "many".
    expect(screen.getByLabelText('Cardinalidade')).toHaveValue('many');
    // …but nothing was written to the draft yet.
    expect(useModelStore.getState().definition.joins[0].cardinality).toBeUndefined();
  });

  it('stores exactly what the user confirms', async () => {
    const user = userEvent.setup();
    withJoin();
    render(<JoinEditor schemaTables={schemaTables()} />);

    await user.selectOptions(screen.getByLabelText('Cardinalidade'), 'one');

    expect(useModelStore.getState().definition.joins[0].cardinality).toBe('one');
  });

  it('warns inline while a repeated table has no key, and stops once it does', () => {
    withJoin('many');
    const { rerender } = render(<JoinEditor schemaTables={schemaTables()} />);

    const warning = screen.getByRole('status');
    expect(within(warning).getByText(/pode duplicar linhas/i)).toBeInTheDocument();
    expect(within(warning).getByText(/\bo\b/)).toBeInTheDocument();

    useModelStore.getState().setTableKey('o', ['id']);
    rerender(<JoinEditor schemaTables={schemaTables()} />);

    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });

  it('never warns for a declared to-one join', () => {
    withJoin('one');
    render(<JoinEditor schemaTables={schemaTables()} />);

    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });

  it('carries the introspected cardinality into an FK-suggested join', async () => {
    const user = userEvent.setup();
    useModelStore.getState().commit({
      primary: 'orders',
      tables: [
        { alias: 'orders', name: 'orders' },
        { alias: 'customers', name: 'customers' },
      ],
      joins: [],
    });
    render(<JoinEditor schemaTables={schemaTables()} />);

    await user.click(screen.getByRole('button', { name: 'orders.customer_id → customers.id' }));

    // customers.id IS the primary key → the FK join is 1:1, not a fan-out.
    expect(useModelStore.getState().definition.joins[0].cardinality).toBe('one');
  });
});

describe('TablePicker key', () => {
  const props = { schemaTables: schemaTables(), loading: false, error: false };

  it('prefills the introspected primary key when a table is added', async () => {
    const user = userEvent.setup();
    render(<TablePicker {...props} />);

    await user.click(screen.getByRole('button', { name: 'Adicionar orders' }));

    expect(useModelStore.getState().definition.tables[0].key).toEqual(['id']);
  });

  it('toggles key columns and clears the key entirely', async () => {
    const user = userEvent.setup();
    useModelStore.getState().commit({
      primary: 'o',
      tables: [{ alias: 'o', name: 'order_items' }],
    });
    render(<TablePicker {...props} />);

    await user.click(screen.getByLabelText('Usar id na chave de o'));
    await user.click(screen.getByLabelText('Usar qty na chave de o'));
    expect(useModelStore.getState().definition.tables[0].key).toEqual(['id', 'qty']);

    await user.click(screen.getByLabelText('Usar id na chave de o'));
    await user.click(screen.getByLabelText('Usar qty na chave de o'));
    expect('key' in useModelStore.getState().definition.tables[0]).toBe(false);
  });

  it('offers the primary key as a one-click default', async () => {
    const user = userEvent.setup();
    useModelStore.getState().commit({
      primary: 'o',
      tables: [{ alias: 'o', name: 'order_items' }],
    });
    render(<TablePicker {...props} />);

    await user.click(screen.getByRole('button', { name: /Usar a chave primária \(id\)/ }));

    expect(useModelStore.getState().definition.tables[0].key).toEqual(['id']);
  });
});
