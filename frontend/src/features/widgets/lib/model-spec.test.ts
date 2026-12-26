// Regression: hydration must tolerate specs written by hand or by the seeder,
// where every optional list/object (filters, orderBy, display, …) may be
// absent — a saved widget must never crash the edit page.
import { describe, expect, it } from 'vitest';
import type { ModelWidgetSpec } from '../types';
import { hydrateModelDraft, modelDraftSpec } from './model-spec';
import { hydratePivotDraft } from './pivot-spec';
import type { PivotWidgetSpec } from '../types';

describe('hydrateModelDraft — sparse specs', () => {
  it('hydrates the exact seeded spec that crashed the edit page (no filters key)', () => {
    const spec = {
      query: {
        dimensions: [{ field: 'country' }],
        metrics: ['revenue'],
        orderBy: [{ ref: 'revenue', dir: 'desc' }],
      },
      params: [],
      map: { labelCol: 'country', valueCol: 'revenue' },
      display: { type: 'bar', style: { title: 'Revenue by country (model)' } },
    } as unknown as ModelWidgetSpec;

    const draft = hydrateModelDraft(spec, 'ds-ulid');

    expect(draft.model.dimensions).toHaveLength(1);
    expect(draft.model.metrics.map((m) => m.ref)).toEqual(['revenue']);
    expect(draft.model.filters).toEqual([]);
    expect(draft.model.orderBy).toEqual([{ ref: 'revenue', dir: 'desc' }]);
    expect(draft.display.type).toBe('bar');
  });

  it('survives a minimal spec with everything optional missing', () => {
    const spec = { query: { metrics: ['revenue'] } } as unknown as ModelWidgetSpec;

    const draft = hydrateModelDraft(spec, null);

    expect(draft.model.dimensions).toEqual([]);
    expect(draft.model.filters).toEqual([]);
    expect(draft.model.orderBy).toEqual([]);
    expect(draft.limit).toBeNull();
    expect(draft.params).toEqual([]);
    // display falls back to a renderable default instead of crashing
    expect(typeof draft.display.type).toBe('string');
  });

  it('keeps the groups of a report that the last step answers with', () => {
    const steps = [{ dimensions: [{ field: 'country' }, { field: 'plan' }], metrics: ['best'] }];
    const draft = hydrateModelDraft(
      {
        query: { dimensions: [{ field: 'day' }], metrics: ['revenue'], steps },
        display: {
          type: 'table',
          style: {},
          report: { groups: [{ col: 'country' }, { col: 'day' }] },
        },
      } as unknown as ModelWidgetSpec,
      'ds-ulid',
    );
    const { query, display } = modelDraftSpec(draft.model, draft.display, draft.limit);
    expect(query.steps).toEqual(steps);
    expect(display.report?.groups).toEqual([{ col: 'country' }]);
  });
});

describe('hydratePivotDraft — sparse specs', () => {
  it('survives a pivot spec without cols/options/filters', () => {
    const spec = {
      pivot: {
        rows: [{ field: 'country' }],
        values: [{ metric: 'revenue' }],
      },
    } as unknown as PivotWidgetSpec;

    const draft = hydratePivotDraft(spec, 'ds-ulid');

    expect(draft.rows).toHaveLength(1);
    expect(draft.cols).toEqual([]);
    expect(draft.values.map((v) => v.metric)).toEqual(['revenue']);
    expect(draft.filters).toEqual([]);
    expect(draft.options.rowTotals).toBeDefined();
  });
});
