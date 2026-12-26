import { beforeEach, describe, expect, it } from 'vitest';
import {
  draftIdentityHash,
  draftSpec,
  isDirty,
  isModelRunnable,
  useBuilderStore,
} from './builder-store';
import type { ModelWidgetSpec, SqlWidgetSpec } from './types';

const store = () => useBuilderStore.getState();

beforeEach(() => {
  store().init({ kind: 'sql', dataSourceUlid: 'ds_1' });
});

describe('commit / undo / redo', () => {
  it('every commit records one undo step; undo/redo round-trips', () => {
    store().setName('First');
    store().endCoalesce();
    store().addColumn('metric', 'total');

    expect(store().past).toHaveLength(2);
    expect(store().draft.mapping.valueCols).toEqual(['total']);

    store().undo();
    expect(store().draft.mapping.valueCols).toEqual([]);
    expect(store().draft.name).toBe('First');

    store().undo();
    expect(store().draft.name).toBe('');

    store().redo();
    store().redo();
    expect(store().draft.name).toBe('First');
    expect(store().draft.mapping.valueCols).toEqual(['total']);
  });

  it('coalesces consecutive commits with the same key into one step', () => {
    store().setName('a');
    store().setName('ab');
    store().setName('abc');
    expect(store().past).toHaveLength(1);

    store().undo();
    expect(store().draft.name).toBe('');
  });

  it('a different coalesce key breaks the run', () => {
    store().setName('a');
    store().setDescription('d');
    store().setName('ab');
    expect(store().past).toHaveLength(3);
  });

  it('caps history at 40 entries', () => {
    for (let i = 0; i < 60; i++) {
      store().commit({ name: `n${i}` });
    }
    expect(store().past).toHaveLength(40);
    // The oldest reachable state is n19 (60 commits, 40 kept).
    for (let i = 0; i < 45; i++) store().undo();
    expect(store().draft.name).toBe('n19');
  });

  it('a new commit clears the redo stack', () => {
    store().commit({ name: 'a' });
    store().commit({ name: 'b' });
    store().undo();
    expect(store().future).toHaveLength(1);
    store().commit({ name: 'c' });
    expect(store().future).toHaveLength(0);
  });
});

describe('typeLocked semantics', () => {
  it('setDisplayType locks; applySuggestion then never overrides', () => {
    expect(store().draft.typeLocked).toBe(false);

    store().applySuggestion('bar');
    expect(store().draft.display.type).toBe('bar');
    expect(store().draft.typeLocked).toBe(false); // suggestions never lock

    store().setDisplayType('donut');
    expect(store().draft.display.type).toBe('donut');
    expect(store().draft.typeLocked).toBe(true);

    store().applySuggestion('line');
    expect(store().draft.display.type).toBe('donut'); // manual choice wins
  });

  it('applySuggestion is a no-op for the current type (no history noise)', () => {
    store().applySuggestion('bar');
    const before = store().past.length;
    store().applySuggestion('bar');
    expect(store().past).toHaveLength(before);
  });

  it('picking a type merges the registry style defaults without clobbering edits', () => {
    store().patchStyle({ title: 'Mine' });
    store().setDisplayType('gauge');
    expect(store().draft.display.style.title).toBe('Mine');
    expect(store().draft.display.style.max).toBe(100); // gauge default
  });
});

describe('sql draft + markRun', () => {
  it('markRun pins lastRunText without recording an undo step', () => {
    store().setSqlText('SELECT 1');
    const past = store().past.length;
    store().markRun('SELECT 1');
    expect(store().past).toHaveLength(past);
    expect(store().draft.sql.lastRunText).toBe('SELECT 1');
  });

  it('switching datasource invalidates the run and the mapping', () => {
    store().setSqlText('SELECT 1');
    store().markRun('SELECT 1');
    store().addColumn('metric', 'total');
    store().setDataSource('ds_2');
    expect(store().draft.sql.lastRunText).toBeNull();
    expect(store().draft.sql.text).toBe('SELECT 1'); // the text survives
    expect(store().draft.mapping).toEqual({ labelCol: null, valueCols: [] });
  });
});

describe('spec derivation + dirty tracking', () => {
  it('draftSpec uses lastRunText and derives the per-type map', () => {
    store().setSqlText('SELECT country, total FROM t');
    store().markRun('SELECT country, total FROM t');
    store().addColumn('dimension', 'country');
    store().addColumn('metric', 'total');
    store().setDisplayType('line');

    const spec = draftSpec(store().draft);
    expect(spec.sql).toBe('SELECT country, total FROM t');
    expect(spec.map).toEqual({ xCol: 'country', series: [{ name: 'total', col: 'total' }] });
    expect(spec.display.type).toBe('line');
  });

  it('init from a saved spec hydrates mapping, locks the type and starts clean', () => {
    const spec: SqlWidgetSpec = {
      sql: 'SELECT c, v FROM t',
      params: [],
      display: { type: 'bar', style: { title: 'T' } },
      map: { labelCol: 'c', valueCol: 'v' },
      limit: 10,
    };
    store().init({ kind: 'sql', widgetUlid: 'w_1', dataSourceUlid: 'ds_1', name: 'W', spec });

    expect(store().draft.typeLocked).toBe(true);
    expect(store().draft.sql.lastRunText).toBe('SELECT c, v FROM t');
    expect(store().draft.mapping).toEqual({ labelCol: 'c', valueCols: ['v'] });
    expect(isDirty(store())).toBe(false);

    store().setName('W2');
    expect(isDirty(store())).toBe(true);

    store().markSaved(draftIdentityHash(store()));
    expect(isDirty(store())).toBe(false);
  });

  it('display-style edits count as dirty (they are saved)', () => {
    expect(isDirty(store())).toBe(false);
    store().patchStyle({ title: 'X' });
    expect(isDirty(store())).toBe(true);
  });
});

// ---- model kind ----

describe('model kind: mutations + undo', () => {
  beforeEach(() => {
    store().init({ kind: 'model', datasetUlid: 'dst_1' });
  });

  it('init seeds the dataset and an empty model draft', () => {
    expect(store().kind).toBe('model');
    expect(store().draft.model).toEqual({
      datasetUlid: 'dst_1',
      dimensions: [],
      calculations: [],
      metrics: [],
      filters: [],
      orderBy: [],
    });
    expect(isModelRunnable(store().draft.model)).toBe(false);
  });

  it('addDimension / addModelMetric record undo steps and round-trip', () => {
    store().addDimension('country');
    store().addModelMetric('revenue');
    expect(store().past).toHaveLength(2);
    expect(store().draft.model.dimensions.map((d) => d.field)).toEqual(['country']);
    expect(store().draft.model.metrics.map((m) => m.ref)).toEqual(['revenue']);
    expect(isModelRunnable(store().draft.model)).toBe(true);

    store().undo();
    expect(store().draft.model.metrics).toHaveLength(0);
    store().undo();
    expect(store().draft.model.dimensions).toHaveLength(0);
    store().redo();
    store().redo();
    expect(store().draft.model.dimensions).toHaveLength(1);
    expect(store().draft.model.metrics).toHaveLength(1);
  });

  it('duplicate refs never add a second row', () => {
    store().addDimension('country');
    store().addModelMetric('revenue');
    const past = store().past.length;
    store().addDimension('country');
    store().addModelMetric('revenue');
    expect(store().draft.model.dimensions).toHaveLength(1);
    expect(store().draft.model.metrics).toHaveLength(1);
    expect(store().past).toHaveLength(past + 2); // commits ran, drafts unchanged
  });

  it('updateDimension coalesces label keystrokes into one undo step', () => {
    store().addDimension('country');
    const id = store().draft.model.dimensions[0].id;
    store().updateDimension(id, { label: 'P' }, 'label');
    store().updateDimension(id, { label: 'Pa' }, 'label');
    store().updateDimension(id, { label: 'País' }, 'label');
    expect(store().past).toHaveLength(2); // add + one coalesced label run
    expect(store().draft.model.dimensions[0].label).toBe('País');
    store().undo();
    expect(store().draft.model.dimensions[0].label).toBeUndefined();
  });

  it('bucket toggling updates the dimension', () => {
    store().addDimension('order_date');
    const id = store().draft.model.dimensions[0].id;
    store().updateDimension(id, { bucket: 'month' });
    expect(store().draft.model.dimensions[0].bucket).toBe('month');
    store().updateDimension(id, { bucket: undefined });
    expect(store().draft.model.dimensions[0].bucket).toBeUndefined();
  });

  it('removing a row prunes orderBy entries that referenced it', () => {
    store().addDimension('country');
    store().addModelMetric('revenue');
    store().setModelOrderBy([{ ref: 'revenue', dir: 'desc' }]);
    const metricId = store().draft.model.metrics[0].id;
    store().removeModelMetric(metricId);
    expect(store().draft.model.orderBy).toEqual([]);
  });

  it('reorder moves dimension and metric rows', () => {
    store().addDimension('country');
    store().addDimension('order_date');
    store().reorderDimensions(0, 1);
    expect(store().draft.model.dimensions.map((d) => d.field)).toEqual(['order_date', 'country']);

    store().addModelMetric('revenue');
    store().addModelMetric('total');
    store().reorderModelMetrics(1, 0);
    expect(store().draft.model.metrics.map((m) => m.ref)).toEqual(['total', 'revenue']);
  });

  it('setDataset resets the model draft (and is undoable)', () => {
    store().addDimension('country');
    store().setLimit(10);
    store().endCoalesce();
    store().setDataset('dst_2');
    expect(store().draft.model).toEqual({
      datasetUlid: 'dst_2',
      dimensions: [],
      calculations: [],
      metrics: [],
      filters: [],
      orderBy: [],
    });
    expect(store().draft.limit).toBeNull();
    store().undo();
    expect(store().draft.model.datasetUlid).toBe('dst_1');
    expect(store().draft.model.dimensions).toHaveLength(1);
  });
});

describe('model kind: spec derivation', () => {
  beforeEach(() => {
    store().init({ kind: 'model', datasetUlid: 'dst_1' });
  });

  it('draftSpec emits the canonical query + display shape', () => {
    store().addDimension('order_date', { bucket: 'month' });
    store().addDimension('country');
    store().addModelMetric('revenue');
    store().setModelOrderBy([{ ref: 'revenue', dir: 'desc' }]);
    store().setLimit(12);

    const spec = draftSpec(store().draft, 'model');
    expect(spec).toEqual({
      query: {
        dimensions: [{ field: 'order_date', bucket: 'month' }, { field: 'country' }],
        metrics: ['revenue'],
        filters: [],
        orderBy: [{ ref: 'revenue', dir: 'desc' }],
        limit: 12,
      },
      display: { type: 'table', style: {} },
    });
  });

  it('label overrides ride in display.style.labels, never in the query', () => {
    store().addDimension('country');
    const id = store().draft.model.dimensions[0].id;
    store().updateDimension(id, { label: 'País' });

    const spec = draftSpec(store().draft, 'model');
    expect(spec.query.dimensions).toEqual([{ field: 'country' }]);
    expect(spec.display.style.labels).toEqual({ country: 'País' });
  });

  it('compiles value filters with type coercion (in list, between pair)', () => {
    store().addModelFilter('total', 'number');
    const gt = store().draft.model.filters[0].id;
    store().updateModelFilter(gt, { op: '>', value: '100' });

    store().addModelFilter('country', 'string');
    const inList = store().draft.model.filters[1].id;
    store().updateModelFilter(inList, { op: 'in', value: 'BR, US' });

    store().addModelFilter('total', 'number');
    const between = store().draft.model.filters[2].id;
    store().updateModelFilter(between, { op: 'between', value: '10', value2: '20' });

    store().addModelFilter('order_date', 'date');
    const isNull = store().draft.model.filters[3].id;
    store().updateModelFilter(isNull, { op: 'is_null' });

    const spec = draftSpec(store().draft, 'model');
    expect(spec.query.filters).toEqual([
      { field: 'total', op: '>', value: 100 },
      { field: 'country', op: 'in', value: ['BR', 'US'] },
      { field: 'total', op: 'between', value: [10, 20] },
      { field: 'order_date', op: 'is_null' },
    ]);
  });

  it('incomplete filter rows do not compile (and never block the preview)', () => {
    store().addModelFilter('country', 'string'); // value still empty
    const spec = draftSpec(store().draft, 'model');
    expect(spec.query.filters).toEqual([]);
  });

  it('param-backed filters wire spec.params', () => {
    store().addModelFilter('order_date', 'date');
    const id = store().draft.model.filters[0].id;
    store().updateModelFilter(id, { op: 'between', useParam: true, param: 'date_range' });

    const spec = draftSpec(store().draft, 'model');
    expect(spec.query.filters).toEqual([
      { field: 'order_date', op: 'between', param: 'date_range' },
    ]);
    expect(spec.params).toEqual([{ name: 'date_range' }]);
  });

  it('dangling orderBy refs are pruned from the spec (kept in the draft)', () => {
    store().addDimension('country');
    store().setModelOrderBy([{ ref: 'revenue', dir: 'desc' }]); // ref not declared
    const spec = draftSpec(store().draft, 'model');
    expect(spec.query.orderBy).toEqual([]);
  });
});

describe('model kind: hydration from a saved spec', () => {
  it('round-trips the spec, locks the type and starts clean', () => {
    const spec: ModelWidgetSpec = {
      query: {
        dimensions: [{ field: 'order_date', bucket: 'month' }, { field: 'country' }],
        metrics: ['revenue'],
        filters: [
          { field: 'total', op: '>', value: 100 },
          { field: 'country', op: 'in', value: ['BR', 'US'] },
          { field: 'order_date', op: 'between', param: 'date_range' },
        ],
        orderBy: [{ ref: 'revenue', dir: 'desc' }],
        limit: 12,
      },
      params: [{ name: 'date_range' }],
      display: { type: 'bar', style: { title: 'T', labels: { country: 'País' } } },
    };
    store().init({
      kind: 'model',
      widgetUlid: 'w_1',
      datasetUlid: 'dst_1',
      name: 'W',
      spec,
    });

    expect(store().draft.typeLocked).toBe(true);
    expect(store().draft.model.datasetUlid).toBe('dst_1');
    expect(store().draft.model.dimensions.map((d) => d.field)).toEqual(['order_date', 'country']);
    expect(store().draft.model.dimensions[1].label).toBe('País');
    expect(store().draft.limit).toBe(12);
    expect(isDirty(store())).toBe(false);

    // The derived spec is byte-identical to what was saved.
    expect(draftSpec(store().draft, 'model')).toEqual(spec);

    store().addModelMetric('total');
    expect(isDirty(store())).toBe(true);
  });
});

describe('setDrill (display.drill, Tier B)', () => {
  it('persists display.drill into the sql spec and removes it with undefined', () => {
    store().init({ kind: 'sql', dataSourceUlid: 'ds_1' });
    store().setDrill({
      enabled: true,
      mode: 'filter',
      emit: [{ from: 'country', as: 'country' }],
    });

    const spec = draftSpec(store().draft, 'sql');
    expect(spec.display.drill).toEqual({
      enabled: true,
      mode: 'filter',
      emit: [{ from: 'country', as: 'country' }],
    });

    store().setDrill(undefined);
    expect(draftSpec(store().draft, 'sql').display.drill).toBeUndefined();
    expect('drill' in store().draft.display).toBe(false);
  });

  it('never changes the Tier A query hash (no preview refetch)', async () => {
    const { querySpecHash } = await import('./lib/spec-hash');
    store().init({ kind: 'sql', dataSourceUlid: 'ds_1' });
    const before = querySpecHash(draftSpec(store().draft, 'sql'));
    store().setDrill({ enabled: true, mode: 'filter', emit: [{ from: 'country' }] });
    expect(querySpecHash(draftSpec(store().draft, 'sql'))).toBe(before);
  });

  it('pivot spec carries drill under display and hydrates it back', () => {
    store().init({ kind: 'pivot', datasetUlid: 'dst_1' });
    store().addPivotAxisField('rows', 'country');
    store().addPivotValue('revenue');
    store().setDrill({ enabled: true, mode: 'filter' });

    const spec = draftSpec(store().draft, 'pivot');
    expect(spec.display).toEqual({ drill: { enabled: true, mode: 'filter' } });

    // Round-trip: init from the emitted spec restores the drill config.
    store().init({ kind: 'pivot', datasetUlid: 'dst_1', spec });
    expect(store().draft.display.drill).toEqual({ enabled: true, mode: 'filter' });
    expect(draftSpec(store().draft, 'pivot').display?.drill?.enabled).toBe(true);
  });

  it('is undoable like any other draft edit', () => {
    store().init({ kind: 'sql', dataSourceUlid: 'ds_1' });
    store().setDrill({ enabled: true, mode: 'filter', emit: [{ from: 'a' }] });
    store().undo();
    expect(store().draft.display.drill).toBeUndefined();
    store().redo();
    expect(store().draft.display.drill?.enabled).toBe(true);
  });
});

it('has nothing to lose after the session is another one', () => {
  store().init({ kind: 'sql', dataSourceUlid: 'ds_1' });
  store().setName('Sales');
  expect(isDirty(store())).toBe(true);

  // The builder is still on the screen when who starts again is taken to another page.
  useBuilderStore.setState(useBuilderStore.getInitialState(), true);
  expect(isDirty(store())).toBe(false);
});
