/**
 * What "salvar como widget" hands the backend.
 *
 * The assertions compare against the shape the widgets feature's own
 * fixtures/validator work with — a spec explore produces must be
 * indistinguishable from one the builder produces, because the server runs
 * the same engine/widget over both.
 */
import { describe, expect, it } from 'vitest';
import { compileFilterDrafts, hydrateModelDraft } from '@/features/widgets/lib/model-spec';
import { querySpecHash } from '@/features/widgets/lib/spec-hash';
import {
  isModelSpec,
  isPivotSpec,
  PIVOT_OPTION_DEFAULTS,
  type ModelWidgetSpec,
  type PivotWidgetSpec,
} from '@/features/widgets/types';
import { makeModelDataset } from '@/features/widgets/__tests__/model-fixtures';
import {
  EXPLORE_ROW_CAP,
  isQuestionRunnable,
  previewSpec,
  questionKind,
  questionSpec,
  saveSpec,
} from '../lib/question-spec';
import { widgetPayloadFor } from '../lib/save';
import type { ExploreQuestion, ExploreStep, ExploreStepInput } from '../types';

const DATASET = makeModelDataset();

let seq = 0;
const step = (input: ExploreStepInput): ExploreStep =>
  ({ ...input, id: `s${seq++}` }) as ExploreStep;

function question(
  steps: Array<ExploreStepInput>,
  viz: ExploreQuestion['viz'] = 'bar',
): ExploreQuestion {
  return {
    source: { kind: 'dataset', datasetUlid: DATASET.ulid, dataSourceUlid: null, table: null },
    steps: steps.map(step),
    viz,
  };
}

const REVENUE_BY_COUNTRY = () =>
  question([
    { kind: 'filter', field: 'country', fieldType: 'string', op: '=', value: 'BR', value2: '' },
    { kind: 'group', field: 'order_date', bucket: 'month' },
    { kind: 'aggregate', metric: 'revenue' },
    { kind: 'sort', ref: 'revenue', dir: 'desc' },
    { kind: 'limit', n: 12 },
  ]);

describe('question → kind=model spec', () => {
  it('compiles the whole chain into the canonical model spec', () => {
    const spec = questionSpec(REVENUE_BY_COUNTRY());

    expect(questionKind(REVENUE_BY_COUNTRY())).toBe('model');
    expect(isModelSpec(spec)).toBe(true);
    expect(spec).toEqual({
      query: {
        dimensions: [{ field: 'order_date', bucket: 'month' }],
        metrics: ['revenue'],
        filters: [{ field: 'country', op: '=', value: 'BR' }],
        orderBy: [{ ref: 'revenue', dir: 'desc' }],
        limit: 12,
      },
      display: { type: 'bar', style: {} },
    });
  });

  it('round-trips through the builder hydration the editor uses', () => {
    const spec = saveSpec(REVENUE_BY_COUNTRY()) as ModelWidgetSpec;

    const draft = hydrateModelDraft(spec, DATASET.ulid);

    expect(draft.model.dimensions.map((d) => d.field)).toEqual(['order_date']);
    expect(draft.model.metrics.map((m) => m.ref)).toEqual(['revenue']);
    expect(draft.model.filters[0]).toMatchObject({ field: 'country', op: '=', value: 'BR' });
    expect(draft.limit).toBe(12);
    expect(draft.display.type).toBe('bar');
  });

  it('prunes incomplete filters and dangling sorts instead of emitting them', () => {
    const spec = questionSpec(
      question([
        { kind: 'filter', field: 'country', fieldType: 'string', op: '=', value: '  ', value2: '' },
        { kind: 'group', field: 'country' },
        { kind: 'sort', ref: 'revenue', dir: 'desc' }, // never aggregated
      ]),
    ) as ModelWidgetSpec;

    expect(spec.query.filters).toEqual([]);
    expect(spec.query.orderBy).toEqual([]);
  });

  it('always caps the preview at the row cap', () => {
    const uncapped = questionSpec(
      question([{ kind: 'group', field: 'country' }]),
    ) as ModelWidgetSpec;
    expect(uncapped.query.limit).toBe(EXPLORE_ROW_CAP);

    const asked = questionSpec(
      question([
        { kind: 'group', field: 'country' },
        { kind: 'limit', n: 5000 },
      ]),
    ) as ModelWidgetSpec;
    expect(asked.query.limit).toBe(EXPLORE_ROW_CAP);
  });

  it('adds the drill plan to the PREVIEW spec only', () => {
    const q = REVENUE_BY_COUNTRY();

    expect((previewSpec(q) as ModelWidgetSpec).display.drill).toEqual({
      enabled: true,
      mode: 'filter',
    });
    expect((saveSpec(q) as ModelWidgetSpec).display.drill).toBeUndefined();
    // Drill is display-only: it must not move the query hash (no refetch).
    expect(querySpecHash(previewSpec(q))).toBe(querySpecHash(saveSpec(q)));
  });
});

describe('question → kind=pivot spec', () => {
  it('sends the last grouping to the column axis', () => {
    const spec = questionSpec(
      question(
        [
          { kind: 'group', field: 'country' },
          { kind: 'group', field: 'order_date', bucket: 'month' },
          { kind: 'aggregate', metric: 'revenue' },
        ],
        'pivot',
      ),
    ) as PivotWidgetSpec;

    expect(isPivotSpec(spec)).toBe(true);
    expect(spec.pivot.rows).toEqual([{ field: 'country' }]);
    expect(spec.pivot.cols).toEqual([{ field: 'order_date', bucket: 'month' }]);
    expect(spec.pivot.values).toEqual([{ metric: 'revenue' }]);
    expect(spec.pivot.options).toEqual(PIVOT_OPTION_DEFAULTS);
  });

  it('keeps a single grouping on the row axis', () => {
    const spec = questionSpec(
      question(
        [
          { kind: 'group', field: 'country' },
          { kind: 'aggregate', metric: 'revenue' },
        ],
        'pivot',
      ),
    ) as PivotWidgetSpec;

    expect(spec.pivot.rows).toEqual([{ field: 'country' }]);
    expect(spec.pivot.cols).toEqual([]);
  });

  it('honours the server-side zone caps', () => {
    const spec = questionSpec(
      question(
        [
          { kind: 'group', field: 'a' },
          { kind: 'group', field: 'b' },
          { kind: 'group', field: 'c' },
          { kind: 'group', field: 'd' },
          { kind: 'group', field: 'e' },
          { kind: 'aggregate', metric: 'm1' },
          { kind: 'aggregate', metric: 'm2' },
          { kind: 'aggregate', metric: 'm3' },
          { kind: 'aggregate', metric: 'm4' },
          { kind: 'aggregate', metric: 'm5' },
          { kind: 'aggregate', metric: 'm6' },
        ],
        'pivot',
      ),
    ) as PivotWidgetSpec;

    expect(spec.pivot.rows.length).toBeLessThanOrEqual(3);
    expect(spec.pivot.cols.length).toBeLessThanOrEqual(2);
    expect(spec.pivot.values).toHaveLength(5);
  });
});

describe('the widget payload', () => {
  it('is the ordinary WidgetPayload the builder posts', () => {
    const q = REVENUE_BY_COUNTRY();

    expect(widgetPayloadFor(q, 'Receita mensal', DATASET.ulid)).toEqual({
      name: 'Receita mensal',
      datasetUlid: DATASET.ulid,
      kind: 'model',
      spec: saveSpec(q),
    });
  });

  it('marks a question with no projection as not runnable (and unsavable)', () => {
    expect(isQuestionRunnable(question([]))).toBe(false);
    expect(isQuestionRunnable(question([{ kind: 'group', field: 'country' }]))).toBe(true);
    // A pivot needs BOTH halves before it means anything.
    expect(isQuestionRunnable(question([{ kind: 'group', field: 'country' }], 'pivot'))).toBe(
      false,
    );
  });

  it('never runs a question whose source is not resolved yet', () => {
    const orphan: ExploreQuestion = {
      source: { kind: 'table', datasetUlid: null, dataSourceUlid: 'ds', table: null },
      steps: [step({ kind: 'group', field: 'country' })],
      viz: 'table',
    };

    expect(isQuestionRunnable(orphan)).toBe(false);
  });
});

describe('a segment of the model', () => {
  const steps: ExploreStepInput[] = [
    { kind: 'segment', segment: 'active' },
    { kind: 'group', field: 'country' },
    { kind: 'aggregate', metric: 'revenue' },
  ];

  it('goes to the widget by its name, in both kinds, and comes back', () => {
    const model = saveSpec(question(steps)) as ModelWidgetSpec;
    expect(model.query.filters).toEqual([{ segment: 'active' }]);
    const pivot = saveSpec(question(steps, 'pivot')) as PivotWidgetSpec;
    expect(pivot.pivot.filters).toEqual([{ segment: 'active' }]);
    expect(compileFilterDrafts(hydrateModelDraft(model, 'x').model.filters)).toEqual([
      { segment: 'active' },
    ]);
  });

  it('asks the server again when it is another one', () => {
    const other = steps.map((s) => (s.kind === 'segment' ? { ...s, segment: 'lost' } : s));
    expect(querySpecHash(saveSpec(question(steps)))).not.toBe(
      querySpecHash(saveSpec(question(other))),
    );
  });
});
