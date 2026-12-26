/**
 * Builder store — pivot kind: zone actions (add/remove/reorder/move between
 * zones), options, filters, undo/redo through commit(), spec derivation and
 * edit hydration.
 */
import { beforeEach, describe, expect, it } from 'vitest';
import { draftSpec, isDirty, useBuilderStore } from './builder-store';
import type { PivotWidgetSpec } from './types';

const DATASET = '01J000000000000000000000D1';

const state = () => useBuilderStore.getState();
const pivot = () => state().draft.pivot;

beforeEach(() => {
  state().init({ kind: 'pivot', datasetUlid: DATASET });
});

describe('init (pivot)', () => {
  it('seeds the pivot draft with the route dataset', () => {
    expect(pivot().datasetUlid).toBe(DATASET);
    expect(pivot().rows).toEqual([]);
    expect(pivot().options).toEqual({
      rowTotals: true,
      colTotals: true,
      grandTotal: true,
      rowSubtotals: false,
    });
    expect(isDirty(state())).toBe(false);
  });

  it('hydrates an existing pivot spec (edit path) and starts clean', () => {
    const spec: PivotWidgetSpec = {
      pivot: {
        rows: [{ field: 'country' }],
        cols: [{ field: 'order_date', bucket: 'quarter' }],
        values: [{ metric: 'revenue' }],
        options: { rowTotals: true, colTotals: false, grandTotal: true, rowSubtotals: true },
        filters: [{ field: 'total', op: '>', value: 100 }],
      },
    };
    state().init({ kind: 'pivot', widgetUlid: 'W1', datasetUlid: DATASET, name: 'P', spec });
    expect(pivot().rows[0]).toMatchObject({ field: 'country' });
    expect(pivot().cols[0]).toMatchObject({ field: 'order_date', bucket: 'quarter' });
    expect(pivot().values[0]).toMatchObject({ metric: 'revenue' });
    expect(pivot().options.colTotals).toBe(false);
    expect(pivot().filters[0]).toMatchObject({ field: 'total', op: '>', value: '100' });
    expect(isDirty(state())).toBe(false);
    // The derived spec round-trips byte-identical.
    expect(draftSpec(state().draft, 'pivot')).toEqual(spec);
  });
});

describe('zone actions', () => {
  it('adds axis fields with dedupe ACROSS rows and cols', () => {
    state().addPivotAxisField('rows', 'country');
    state().addPivotAxisField('cols', 'country'); // already on an axis → no-op
    state().addPivotAxisField('rows', 'country'); // dup → no-op
    state().addPivotAxisField('cols', 'order_date', { bucket: 'month' });
    expect(pivot().rows.map((r) => r.field)).toEqual(['country']);
    expect(pivot().cols).toHaveLength(1);
    expect(pivot().cols[0]).toMatchObject({ field: 'order_date', bucket: 'month' });
  });

  it('adds values with dedupe and removes by id', () => {
    state().addPivotValue('revenue');
    state().addPivotValue('revenue');
    state().addPivotValue('total');
    expect(pivot().values.map((v) => v.metric)).toEqual(['revenue', 'total']);
    state().removePivotValue(pivot().values[0].id);
    expect(pivot().values.map((v) => v.metric)).toEqual(['total']);
  });

  it('updates an axis bucket and removes axis fields', () => {
    state().addPivotAxisField('rows', 'order_date');
    const id = pivot().rows[0].id;
    state().updatePivotAxisField('rows', id, { bucket: 'quarter' });
    expect(pivot().rows[0].bucket).toBe('quarter');
    state().updatePivotAxisField('rows', id, { bucket: undefined });
    expect(pivot().rows[0].bucket).toBeUndefined();
    state().removePivotAxisField('rows', id);
    expect(pivot().rows).toEqual([]);
  });

  it('reorders within a zone', () => {
    state().addPivotAxisField('rows', 'a');
    state().addPivotAxisField('rows', 'b');
    state().addPivotAxisField('rows', 'c');
    state().reorderPivotZone('rows', 0, 2);
    expect(pivot().rows.map((r) => r.field)).toEqual(['b', 'c', 'a']);
    state().addPivotValue('m1');
    state().addPivotValue('m2');
    state().reorderPivotZone('values', 1, 0);
    expect(pivot().values.map((v) => v.metric)).toEqual(['m2', 'm1']);
  });

  it('moves between axes in ONE undo step, keeping the bucket', () => {
    state().addPivotAxisField('rows', 'order_date', { bucket: 'month' });
    const id = pivot().rows[0].id;
    const undoDepth = state().past.length;
    state().movePivotEntry('rows', 'cols', id);
    expect(pivot().rows).toEqual([]);
    expect(pivot().cols[0]).toMatchObject({ field: 'order_date', bucket: 'month' });
    expect(state().past.length).toBe(undoDepth + 1);
    state().undo();
    expect(pivot().rows[0]).toMatchObject({ field: 'order_date', bucket: 'month' });
    expect(pivot().cols).toEqual([]);
  });

  it('converts axis ↔ values on cross-zone moves (numeric refs)', () => {
    state().addPivotAxisField('rows', 'total');
    state().movePivotEntry('rows', 'values', pivot().rows[0].id);
    expect(pivot().rows).toEqual([]);
    expect(pivot().values[0]).toMatchObject({ metric: 'total' });
    state().movePivotEntry('values', 'cols', pivot().values[0].id);
    expect(pivot().values).toEqual([]);
    expect(pivot().cols[0]).toMatchObject({ field: 'total' });
  });

  it('ignores a move that would duplicate the target ref', () => {
    state().addPivotAxisField('rows', 'total');
    state().addPivotValue('total');
    const rowId = pivot().rows[0].id;
    state().movePivotEntry('rows', 'values', rowId); // 'total' already a value
    expect(pivot().rows.map((r) => r.field)).toEqual(['total']);
    expect(pivot().values).toHaveLength(1);
  });
});

describe('options + filters', () => {
  it('setPivotOption maps the four toggles onto spec.pivot.options', () => {
    state().setPivotOption('rowSubtotals', true);
    state().setPivotOption('grandTotal', false);
    expect(pivot().options).toEqual({
      rowTotals: true,
      colTotals: true,
      grandTotal: false,
      rowSubtotals: true,
    });
  });

  it('filter rows add/update/remove (the model mechanism on pivot.filters)', () => {
    state().addPivotFilter('total', 'number');
    const id = pivot().filters[0].id;
    state().updatePivotFilter(id, { op: '>', value: '100' });
    expect(pivot().filters[0]).toMatchObject({ field: 'total', op: '>', value: '100' });
    const spec = draftSpec(state().draft, 'pivot');
    expect(spec.pivot.filters).toEqual([{ field: 'total', op: '>', value: 100 }]);
    state().removePivotFilter(id);
    expect(pivot().filters).toEqual([]);
  });

  it('a different dataset resets every zone and filter', () => {
    state().addPivotAxisField('rows', 'country');
    state().addPivotValue('revenue');
    state().addPivotFilter('total', 'number');
    state().setPivotDataset('OTHER');
    expect(pivot()).toEqual({
      datasetUlid: 'OTHER',
      calculations: [],
      rows: [],
      cols: [],
      values: [],
      options: { rowTotals: true, colTotals: true, grandTotal: true, rowSubtotals: false },
      filters: [],
    });
  });
});

describe('undo/redo', () => {
  it('every pivot action is one undo step through commit()', () => {
    state().addPivotAxisField('rows', 'country');
    state().addPivotValue('revenue');
    state().setPivotOption('rowSubtotals', true);
    expect(state().past).toHaveLength(3);

    state().undo();
    expect(pivot().options.rowSubtotals).toBe(false);
    state().undo();
    expect(pivot().values).toEqual([]);
    state().undo();
    expect(pivot().rows).toEqual([]);

    state().redo();
    state().redo();
    state().redo();
    expect(pivot().rows.map((r) => r.field)).toEqual(['country']);
    expect(pivot().values.map((v) => v.metric)).toEqual(['revenue']);
    expect(pivot().options.rowSubtotals).toBe(true);
  });
});
