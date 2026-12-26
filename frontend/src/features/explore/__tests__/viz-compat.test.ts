import { describe, expect, it } from 'vitest';
import type { ResultColumn } from '@/features/widgets/types';
import { fallbackViz, questionMapping, vizAccepts, vizOptions } from '../lib/viz-compat';
import {
  EXPLORE_VIZ,
  type ExploreQuestion,
  type ExploreStep,
  type ExploreStepInput,
} from '../types';

const COLUMNS: ResultColumn[] = [
  { name: 'country', type: 'string' },
  { name: 'order_date', type: 'date' },
  { name: 'revenue', type: 'number' },
  { name: 'orders', type: 'number' },
];

let seq = 0;
const step = (input: ExploreStepInput): ExploreStep =>
  ({ ...input, id: `s${seq++}` }) as ExploreStep;

function question(steps: Array<ExploreStepInput>, viz: ExploreQuestion['viz'] = 'table') {
  return {
    source: { kind: 'dataset' as const, datasetUlid: 'ds', dataSourceUlid: null, table: null },
    steps: steps.map(step),
    viz,
  };
}

describe('viz gating', () => {
  it('table takes anything, including an empty question', () => {
    expect(vizAccepts('table', question([]), COLUMNS)).toEqual({ ok: true });
  });

  it('bar needs one grouping and exactly one metric', () => {
    expect(
      vizAccepts('bar', question([{ kind: 'aggregate', metric: 'revenue' }]), COLUMNS),
    ).toEqual({ ok: false, reasonKey: 'builder:viz.reasons.needDimension' });

    expect(
      vizAccepts(
        'bar',
        question([
          { kind: 'group', field: 'country' },
          { kind: 'aggregate', metric: 'revenue' },
        ]),
        COLUMNS,
      ),
    ).toEqual({ ok: true });

    expect(
      vizAccepts(
        'bar',
        question([
          { kind: 'group', field: 'country' },
          { kind: 'aggregate', metric: 'revenue' },
          { kind: 'aggregate', metric: 'orders' },
        ]),
        COLUMNS,
      ),
    ).toEqual({ ok: false, reasonKey: 'builder:viz.reasons.singleMetric' });
  });

  it('kpis refuses a grouping and needs a metric', () => {
    expect(vizAccepts('kpis', question([{ kind: 'group', field: 'country' }]), COLUMNS)).toEqual({
      ok: false,
      reasonKey: 'builder:viz.reasons.needMetric',
    });

    expect(
      vizAccepts('kpis', question([{ kind: 'aggregate', metric: 'revenue' }]), COLUMNS),
    ).toEqual({ ok: true });
  });

  it('line takes one grouping and any number of metrics', () => {
    expect(
      vizAccepts(
        'line',
        question([
          { kind: 'group', field: 'order_date', bucket: 'month' },
          { kind: 'aggregate', metric: 'revenue' },
          { kind: 'aggregate', metric: 'orders' },
        ]),
        COLUMNS,
      ),
    ).toEqual({ ok: true });
  });

  it('pivot needs both a grouping and a metric, and says which is missing', () => {
    expect(vizAccepts('pivot', question([]), COLUMNS)).toEqual({
      ok: false,
      reasonKey: 'explore:viz.reasons.pivotNeedsGroup',
    });
    expect(vizAccepts('pivot', question([{ kind: 'group', field: 'country' }]), COLUMNS)).toEqual({
      ok: false,
      reasonKey: 'explore:viz.reasons.pivotNeedsMetric',
    });
    expect(
      vizAccepts(
        'pivot',
        question([
          { kind: 'group', field: 'country' },
          { kind: 'aggregate', metric: 'revenue' },
        ]),
        COLUMNS,
      ),
    ).toEqual({ ok: true });
  });

  it('every viz gets a verdict, and a refusal always carries a reason', () => {
    const options = vizOptions(EXPLORE_VIZ, question([]), COLUMNS);

    expect(options.map((option) => option.viz)).toEqual([...EXPLORE_VIZ]);
    for (const { accept } of options) {
      if (!accept.ok) expect(accept.reasonKey).not.toBe('');
    }
  });

  it('the first grouping is what plays the label column', () => {
    expect(
      questionMapping(
        question([
          { kind: 'group', field: 'country' },
          { kind: 'group', field: 'order_date' },
          { kind: 'aggregate', metric: 'revenue' },
        ]),
      ),
    ).toEqual({
      labelCol: 'country',
      groupCols: ['order_date'],
      valueCols: ['revenue'],
      calculations: [],
    });
  });

  it('falls back to table only when the current viz stopped fitting', () => {
    const good = question(
      [
        { kind: 'group', field: 'country' },
        { kind: 'aggregate', metric: 'revenue' },
      ],
      'bar',
    );
    expect(fallbackViz(good, COLUMNS)).toBe('bar');

    const stranded = question([{ kind: 'group', field: 'country' }], 'kpis');
    expect(fallbackViz(stranded, COLUMNS)).toBe('table');
  });
});
