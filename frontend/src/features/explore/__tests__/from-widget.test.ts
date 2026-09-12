/**
 * "Explorar a partir deste widget" and the click → step transforms.
 */
import { describe, expect, it } from 'vitest';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import type { Widget } from '@/features/widgets/types';
import { detailQuestion, filterStepsFromHit } from '../lib/drill-steps';
import { questionFromWidget } from '../lib/from-widget';
import { questionSpec } from '../lib/question-spec';
import type { ExploreQuestion, ExploreStep } from '../types';

const CATALOG: CatalogItem[] = [
  { kind: 'metric', name: 'revenue', label: 'Receita', type: 'number', origin: '__metrics__' },
  { kind: 'field', name: 'country', label: 'País', type: 'string', origin: 't' },
  { kind: 'field', name: 'status', label: 'Status', type: 'string', origin: 't' },
  { kind: 'field', name: 'total', label: 'Total', type: 'number', origin: 't' },
];

let seq = 0;
const makeId = () => `s${seq++}`;

function widget(spec: Widget['spec'], overrides: Partial<Widget> = {}): Widget {
  return {
    ulid: '01J0000000000000000000000W',
    name: 'Receita por país',
    description: null,
    kind: 'model',
    dataSource: { ulid: 'ds', name: 'Produção', engine: 'mysql' },
    dataset: { ulid: 'model-1', name: 'Vendas' },
    specHash: null,
    createdAt: null,
    updatedAt: null,
    spec,
    ...overrides,
  };
}

describe('a saved widget, re-opened as a question', () => {
  it('rebuilds the whole chain from a model spec', () => {
    const question = questionFromWidget(
      widget({
        query: {
          dimensions: [{ field: 'country' }],
          metrics: ['revenue'],
          filters: [{ field: 'status', op: '=', value: 'paid' }],
          orderBy: [{ ref: 'revenue', dir: 'desc' }],
          limit: 20,
        },
        display: { type: 'bar', style: { title: 'x' } },
      }),
      makeId,
    );

    expect(question?.source).toEqual({
      kind: 'dataset',
      datasetUlid: 'model-1',
      dataSourceUlid: null,
      table: null,
    });
    expect(question?.viz).toBe('bar');
    expect(question?.steps.map((step) => step.kind)).toEqual([
      'filter',
      'group',
      'aggregate',
      'sort',
      'limit',
    ]);
    // …and re-compiling it gives the same query back.
    const spec = questionSpec(question as ExploreQuestion);
    expect(spec).toMatchObject({
      query: {
        dimensions: [{ field: 'country' }],
        metrics: ['revenue'],
        filters: [{ field: 'status', op: '=', value: 'paid' }],
        orderBy: [{ ref: 'revenue', dir: 'desc' }],
        limit: 20,
      },
    });
  });

  it('reads a pivot widget as a pivot question (rows then cols)', () => {
    const question = questionFromWidget(
      widget(
        {
          pivot: {
            rows: [{ field: 'country' }],
            cols: [{ field: 'status' }],
            values: [{ metric: 'revenue' }],
          },
        },
        { kind: 'pivot' },
      ),
      makeId,
    );

    expect(question?.viz).toBe('pivot');
    expect(question?.steps.map((step) => step.kind)).toEqual(['group', 'group', 'aggregate']);
    expect(questionSpec(question as ExploreQuestion)).toMatchObject({
      pivot: { rows: [{ field: 'country' }], cols: [{ field: 'status' }] },
    });
  });

  it('falls back to the table viz for a display explore cannot show', () => {
    const question = questionFromWidget(
      widget({
        query: {
          dimensions: [{ field: 'country' }],
          metrics: ['revenue'],
          filters: [],
          orderBy: [],
        },
        display: { type: 'funnel', style: {} },
      }),
      makeId,
    );

    expect(question?.viz).toBe('table');
  });

  it('refuses a SQL widget instead of opening something broken', () => {
    expect(
      questionFromWidget(
        widget(
          { sql: 'select 1', params: [], display: { type: 'table', style: {} } },
          { kind: 'sql' },
        ),
        makeId,
      ),
    ).toBeNull();
  });
});

describe('a click on the result', () => {
  const base: ExploreQuestion = {
    source: { kind: 'dataset', datasetUlid: 'model-1', dataSourceUlid: null, table: null },
    steps: [
      { id: 'a', kind: 'group', field: 'country' },
      { id: 'b', kind: 'aggregate', metric: 'revenue' },
      { id: 'c', kind: 'limit', n: 25 },
    ] as ExploreStep[],
    viz: 'bar',
  };

  it('turns a hit into one filter per emitted key', () => {
    const steps = filterStepsFromHit({ country: 'BR', status: 'paid' }, CATALOG, base.steps);

    expect(steps).toEqual([
      { kind: 'filter', field: 'country', fieldType: 'string', op: '=', value: 'BR', value2: '' },
      { kind: 'filter', field: 'status', fieldType: 'string', op: '=', value: 'paid', value2: '' },
    ]);
  });

  it('does not add a filter that is already there', () => {
    const withFilter: ExploreStep[] = [
      ...base.steps,
      {
        id: 'd',
        kind: 'filter',
        field: 'country',
        fieldType: 'string',
        op: '=',
        value: 'BR',
        value2: '',
      },
    ];

    expect(filterStepsFromHit({ country: 'BR' }, CATALOG, withFilter)).toEqual([]);
  });

  it('"ver detalhe" keeps the filters, drops the aggregation and shows rows', () => {
    const detail = detailQuestion(base, { country: 'BR' }, CATALOG, makeId);

    expect(detail.viz).toBe('table');
    expect(detail.steps.filter((step) => step.kind === 'aggregate')).toEqual([]);
    expect(detail.steps.filter((step) => step.kind === 'filter')).toHaveLength(1);
    // The row limit the user set survives the jump.
    expect(detail.steps.filter((step) => step.kind === 'limit')).toHaveLength(1);
    expect(
      detail.steps.filter((step) => step.kind === 'group').map((step) => step.kind),
    ).toHaveLength(3);
    expect(detail.source).toEqual(base.source);
  });
});
