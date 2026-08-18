import { beforeEach, describe, expect, it } from 'vitest';
import { isModelDirty, toWireDefinition, useModelStore } from '../model-store';
import { isCalculatedField } from '../types';
import { makeSchemaTables, makeSqlDataset } from './fixtures';

const [ordersSchema, customersSchema] = makeSchemaTables();

const addOrders = () =>
  useModelStore.getState().addTable({ name: 'orders', columns: ordersSchema?.columns ?? [] });
const addCustomers = () =>
  useModelStore.getState().addTable({ name: 'customers', columns: customersSchema?.columns ?? [] });

beforeEach(() => {
  useModelStore.getState().init({});
});

describe('model-store', () => {
  it('addTable makes the first table primary and auto-includes its columns as fields', () => {
    addOrders();
    const { definition } = useModelStore.getState();
    expect(definition.primary).toBe('orders');
    expect(definition.tables).toEqual([{ alias: 'orders', name: 'orders' }]);
    expect(definition.fields.map((field) => field.name)).toEqual([
      'id',
      'customer_id',
      'total',
      'created_at',
    ]);
    expect(definition.fields.find((field) => field.name === 'total')?.type).toBe('number');
    expect(definition.fields.find((field) => field.name === 'created_at')?.type).toBe('datetime');
  });

  it('addTable dedupes aliases and field names when the same table is added twice', () => {
    addOrders();
    addOrders();
    const { definition } = useModelStore.getState();
    expect(definition.tables.map((table) => table.alias)).toEqual(['orders', 'orders_2']);
    const names = definition.fields.map((field) => field.name);
    expect(new Set(names).size).toBe(names.length);
    expect(names).toContain('orders_2_id');
  });

  it('commit history: undo/redo round-trips definition snapshots', () => {
    addOrders();
    addCustomers();
    expect(useModelStore.getState().definition.tables).toHaveLength(2);
    useModelStore.getState().undo();
    expect(useModelStore.getState().definition.tables).toHaveLength(1);
    useModelStore.getState().redo();
    expect(useModelStore.getState().definition.tables).toHaveLength(2);
  });

  it('renameAlias coalesces keystrokes into one undo step and cascades everywhere', () => {
    addOrders();
    addCustomers();
    useModelStore
      .getState()
      .addJoin({ left: 'orders', right: 'customers', type: 'left', on: [{ left: 'customer_id', right: 'id' }] });
    useModelStore.getState().renameAlias('orders', 'o');
    useModelStore.getState().renameAlias('o', 'ord');
    const { definition } = useModelStore.getState();
    expect(definition.primary).toBe('ord');
    expect(definition.joins[0]?.left).toBe('ord');
    expect(
      definition.fields.every((field) => isCalculatedField(field) || field.table !== 'orders'),
    ).toBe(true);
    useModelStore.getState().undo(); // one step: both renames coalesced
    expect(useModelStore.getState().definition.primary).toBe('orders');
    // invalid or duplicate targets are rejected
    useModelStore.getState().renameAlias('orders', '1bad');
    useModelStore.getState().renameAlias('orders', 'customers');
    expect(useModelStore.getState().definition.tables[0]?.alias).toBe('orders');
  });

  it('removeTable cascades joins, its column fields and dependent metrics', () => {
    addOrders();
    addCustomers();
    useModelStore
      .getState()
      .addJoin({ left: 'orders', right: 'customers', type: 'left', on: [{ left: 'customer_id', right: 'id' }] });
    useModelStore
      .getState()
      .addMetric({ name: 'buyers', label: 'Buyers', agg: 'countDistinct', field: 'customers_id' });
    useModelStore
      .getState()
      .addMetric({ name: 'revenue', label: 'Revenue', agg: 'sum', field: 'total' });
    useModelStore.getState().addMetric({
      name: 'br_orders',
      label: 'BR orders',
      agg: 'count',
      field: '*',
      filter: [{ field: 'country', op: 'eq', value: 'BR' }],
    });

    useModelStore.getState().removeTable('customers');
    const { definition } = useModelStore.getState();
    expect(definition.tables.map((table) => table.alias)).toEqual(['orders']);
    expect(definition.joins).toEqual([]);
    expect(
      definition.fields.every((field) => isCalculatedField(field) || field.table === 'orders'),
    ).toBe(true);
    // buyers (field gone) and br_orders (filter field gone) drop; revenue stays
    expect(definition.metrics.map((metric) => metric.name)).toEqual(['revenue']);
  });

  it('removing the primary table promotes the next remaining table', () => {
    addOrders();
    addCustomers();
    useModelStore.getState().removeTable('orders');
    expect(useModelStore.getState().definition.primary).toBe('customers');
  });

  it('markSaved/isModelDirty track the draft identity including entity fields', () => {
    addOrders();
    expect(isModelDirty(useModelStore.getState())).toBe(true);
    useModelStore.getState().markSaved();
    expect(isModelDirty(useModelStore.getState())).toBe(false);
    useModelStore.getState().setName('Vendas');
    expect(isModelDirty(useModelStore.getState())).toBe(true);
  });
});

describe('model-store (sql mode)', () => {
  const initSql = () => useModelStore.getState().init({ mode: 'sql' });

  it('init picks the mode at creation and derives it when editing a sql dataset', () => {
    initSql();
    expect(useModelStore.getState().mode).toBe('sql');

    useModelStore.getState().init({ dataset: makeSqlDataset() });
    const state = useModelStore.getState();
    expect(state.mode).toBe('sql');
    expect(state.definition.sql).toContain(':country');
    expect(state.definition.params).toEqual([{ name: 'country', type: 'string' }]);
    // sql column fields are drafted with the table:'' sentinel
    expect(state.definition.fields).toEqual([
      { name: 'country', label: 'Country', type: 'string', table: '', column: 'country' },
      { name: 'total', label: 'Total', type: 'number', table: '', column: 'total' },
    ]);
    expect(isModelDirty(state)).toBe(false);
  });

  it('setSql coalesces keystrokes into one undo step', () => {
    initSql();
    useModelStore.getState().setSql('SELECT 1');
    useModelStore.getState().setSql('SELECT 1 FROM orders');
    expect(useModelStore.getState().definition.sql).toBe('SELECT 1 FROM orders');
    useModelStore.getState().undo();
    expect(useModelStore.getState().definition.sql).toBe('');
  });

  it('declareParam/updateParam/removeParam go through commit/undo', () => {
    initSql();
    useModelStore.getState().declareParam('country');
    useModelStore.getState().declareParam('country'); // duplicate → no-op
    useModelStore.getState().declareParam('1bad'); // invalid → no-op
    expect(useModelStore.getState().definition.params).toEqual([
      { name: 'country', type: 'string' },
    ]);

    useModelStore.getState().updateParam('country', { type: 'number', required: true });
    expect(useModelStore.getState().definition.params).toEqual([
      { name: 'country', type: 'number', required: true },
    ]);

    useModelStore.getState().undo();
    expect(useModelStore.getState().definition.params).toEqual([
      { name: 'country', type: 'string' },
    ]);

    useModelStore.getState().removeParam('country');
    expect(useModelStore.getState().definition.params).toEqual([]);
  });

  it('applyProbeColumns merges: keeps edited fields, appends new, flags removed', () => {
    initSql();
    useModelStore.getState().applyProbeColumns([{ name: 'country', type: 'string' }]);
    expect(useModelStore.getState().definition.fields).toEqual([
      { name: 'country', label: 'Country', type: 'string', table: '', column: 'country' },
    ]);
    expect(useModelStore.getState().probeColumns).toEqual(['country']);

    // user edits survive a re-probe of the same column
    const field = useModelStore.getState().definition.fields[0];
    if (field && !isCalculatedField(field)) {
      useModelStore.getState().updateField('country', { ...field, label: 'País' });
    }
    useModelStore.getState().applyProbeColumns([
      { name: 'country', type: 'number' },
      { name: 'total', type: 'number' },
    ]);
    expect(useModelStore.getState().definition.fields).toEqual([
      { name: 'country', label: 'País', type: 'string', table: '', column: 'country' },
      { name: 'total', label: 'Total', type: 'number', table: '', column: 'total' },
    ]);

    // a vanished column keeps its field; probeColumns exposes the flag source
    useModelStore.getState().applyProbeColumns([{ name: 'total', type: 'number' }]);
    expect(
      useModelStore.getState().definition.fields.map((entry) => entry.name),
    ).toEqual(['country', 'total']);
    expect(useModelStore.getState().probeColumns).toEqual(['total']);
  });

  it('toWireDefinition strips the sentinel for sql and omits base for tables', () => {
    initSql();
    useModelStore.getState().setSql('SELECT country FROM customers WHERE country = :country');
    useModelStore.getState().declareParam('country');
    useModelStore.getState().applyProbeColumns([{ name: 'country', type: 'string' }]);
    const state = useModelStore.getState();
    expect(toWireDefinition(state.definition, state.mode)).toEqual({
      base: 'sql',
      sql: 'SELECT country FROM customers WHERE country = :country',
      params: [{ name: 'country', type: 'string' }],
      fields: [{ name: 'country', label: 'Country', type: 'string', column: 'country' }],
      metrics: [],
    });

    useModelStore.getState().init({});
    addOrders();
    const tablesState = useModelStore.getState();
    const wire = toWireDefinition(tablesState.definition, tablesState.mode);
    expect('base' in wire).toBe(false);
    expect('sql' in wire).toBe(false);
  });

  it('sql mode keeps the draft when the data source changes (only the probe resets)', () => {
    initSql();
    useModelStore.getState().setSql('SELECT 1');
    useModelStore.getState().applyProbeColumns([{ name: 'one', type: 'number' }]);
    useModelStore.getState().setDataSource('01J00000000000000000000002');
    const state = useModelStore.getState();
    expect(state.definition.sql).toBe('SELECT 1');
    expect(state.definition.fields).toHaveLength(1);
    expect(state.probeColumns).toBeNull();
  });
});
