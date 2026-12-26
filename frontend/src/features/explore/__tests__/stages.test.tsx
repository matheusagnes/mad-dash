/** A question about the answer to another one, on the screen, in the link and when it is saved. */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { hydrateModelDraft, modelDraftSpec } from '@/features/widgets/lib/model-spec';
import { hydratePivotDraft, pivotDraftSpec } from '@/features/widgets/lib/pivot-spec';
import { querySpecHash } from '@/features/widgets/lib/spec-hash';
import type { ModelWidgetSpec, PivotWidgetSpec, Widget } from '@/features/widgets/types';
import { formulasApi } from '@/features/formulas/api';
import { QuestionSummary } from '../components/QuestionSummary';
import { StepAdders } from '../components/StepAdders';
import { StepTrail } from '../components/StepTrail';
import { questionFromWidget } from '../lib/from-widget';
import { isQuestionRunnable, replacingSpec, saveSpec, stageSpec } from '../lib/question-spec';
import { aggregationsFor, freeName, stageCatalogs } from '../lib/stages';
import { decodeQuestion, encodeQuestion } from '../lib/url-state';
import { vizAccepts } from '../lib/viz-compat';
import { useExploreStore } from '../store';
import type { ExploreQuestion, ExploreStep } from '../types';

const metric = (name: string, label: string, agg: 'sum' | 'avg' | 'max', field: string) =>
  ({
    kind: 'metric',
    name,
    label,
    type: 'number',
    origin: '__metrics__',
    metric: { name, label, agg, field },
  }) as CatalogItem;
const field = (name: string, label: string, type: CatalogItem['type']): CatalogItem => ({
  kind: 'field',
  name,
  label,
  type,
  origin: 'o',
});
const catalog = [
  metric('revenue', 'Receita', 'sum', 'total'),
  metric('ticket', 'Ticket', 'avg', 'total'),
  metric('last', 'Último dia', 'max', 'day'),
  field('seller', 'Vendedor', 'string'),
  field('day', 'Dia', 'date'),
  field('total', 'Total', 'number'),
];

const chain: ExploreStep[] = [
  { id: 'a', kind: 'group', field: 'seller' },
  { id: 'b', kind: 'group', field: 'day', bucket: 'month' },
  { id: 'c', kind: 'aggregate', metric: 'revenue' },
  { id: 'd', kind: 'sort', ref: 'revenue', dir: 'desc' },
  { id: 'e', kind: 'limit', n: 10 },
  { id: 'f', kind: 'next' },
  { id: 'g', kind: 'group', field: 'seller' },
  {
    id: 'h',
    kind: 'measure',
    measure: { name: 'mean', label: 'Média de Receita', agg: 'avg', field: 'revenue' },
  },
];
const question = (steps: ExploreStep[], rest: Partial<ExploreQuestion> = {}): ExploreQuestion => ({
  source: { kind: 'dataset', datasetUlid: 'model', dataSourceUlid: null, table: null },
  steps,
  viz: 'table',
  ...rest,
});

describe('a chain of questions', () => {
  it('becomes the steps of one query, and only what is chosen limits the ones before the last', () => {
    const spec = saveSpec(question(chain)) as ModelWidgetSpec;
    expect(spec.query).toEqual({
      dimensions: [{ field: 'seller' }, { field: 'day', bucket: 'month' }],
      metrics: ['revenue'],
      filters: [],
      orderBy: [{ ref: 'revenue', dir: 'desc' }],
      limit: 10,
      steps: [
        {
          dimensions: [{ field: 'seller' }],
          metrics: ['mean'],
          measures: [{ name: 'mean', label: 'Média de Receita', agg: 'avg', field: 'revenue' }],
          filters: [],
          orderBy: [],
          limit: 100,
        },
      ],
    });
    const free = saveSpec(question(chain.filter((step) => step.kind !== 'limit')));
    expect((free as ModelWidgetSpec).query.limit).toBeUndefined();
  });

  it('comes back from its link and from the widget that it was saved as', () => {
    const asked = question(chain, { widget: 'w1' });
    const again = decodeQuestion(encodeQuestion(asked));
    expect(again?.widget).toBe('w1');
    expect(again && saveSpec(again)).toEqual(saveSpec(asked));

    let n = 0;
    for (const viz of ['table', 'pivot'] as const) {
      const spec = saveSpec(question(chain, { viz }));
      const widget = { ulid: 'w1', dataset: { ulid: 'model', name: 'x' }, spec } as Widget;
      const opened = questionFromWidget(widget, () => `n${++n}`);
      expect(opened?.widget).toBe('w1');
      expect(opened && saveSpec(opened)).toEqual(spec);
    }
  });

  it('gives a table with its rows from the answer', () => {
    const spec = saveSpec(question(chain, { viz: 'pivot' })) as PivotWidgetSpec;
    expect(spec.pivot).toMatchObject({
      rows: [{ field: 'seller' }],
      values: [{ metric: 'mean' }],
      from: { metrics: ['revenue'], limit: 10 },
    });
  });

  it('names only what the step before gives', () => {
    const [, second] = stageCatalogs(question(chain), catalog);
    expect(second.map(({ name, kind, type }) => `${kind} ${name} ${type}`)).toEqual([
      'field seller string',
      'field day date',
      'field revenue number',
      'metric mean number',
    ]);
  });

  it('does not offer to add averages up', () => {
    const steps: ExploreStep[] = [
      { id: 'a', kind: 'group', field: 'seller' },
      { id: 'b', kind: 'aggregate', metric: 'ticket' },
      { id: 'c', kind: 'aggregate', metric: 'last' },
      { id: 'd', kind: 'next' },
      { id: 'e', kind: 'next' },
    ];
    const names = stageCatalogs(question(steps), catalog)[2];
    const of = (name: string) => names.find((item) => item.name === name);
    expect(aggregationsFor(of('ticket'))).not.toContain('sum');
    expect(aggregationsFor(of('ticket'))).not.toContain('avg');
    expect(of('last')?.type).toBe('date');
  });

  it('draws what a step that keeps the columns passes on', () => {
    const steps: ExploreStep[] = [
      { id: 'a', kind: 'group', field: 'seller' },
      { id: 'b', kind: 'aggregate', metric: 'revenue' },
      { id: 'c', kind: 'next' },
    ];
    expect(isQuestionRunnable(question(steps))).toBe(true);
    expect(vizAccepts('bar', question(steps)).ok).toBe(true);
    expect(vizAccepts('pivot', question(steps)).ok).toBe(false);
  });

  it('shows each step without the ones after it', () => {
    const first = stageSpec(question(chain), 0);
    expect(first.query.steps).toBeUndefined();
    expect(first.query.limit).toBe(10);
    expect(stageSpec(question(chain), 1).query.steps).toHaveLength(1);
  });

  it('gives a new column a name that nothing has', () => {
    expect(freeName('Prévia do mês!', catalog)).toBe('previa_do_mes');
    expect(freeName('Total', catalog)).toBe('total_2');
    expect(freeName('2º lugar', catalog)).toMatch(/^[a-z][a-z0-9_]*$/);
    expect(freeName('田中', catalog)).toMatch(/^[a-z][a-z0-9_]*$/);
  });
});

describe('saved over the widget it is from', () => {
  const original: ModelWidgetSpec = {
    query: {
      dimensions: [{ field: 'seller' }],
      metrics: ['revenue'],
      filters: [{ field: 'day', op: '>=', param: 'since' }],
      orderBy: [],
    },
    params: [{ name: 'since', type: 'date', default: 'this-year' }] as ModelWidgetSpec['params'],
    display: { type: 'donut', style: { title: 'Vendas' } },
  };

  it('keeps the look, the parameters, and does not cut the rows', () => {
    const widget = { ulid: 'w1', dataset: { ulid: 'model', name: 'x' }, spec: original } as Widget;
    const opened = questionFromWidget(widget, () => 'x');
    expect(opened && replacingSpec(opened, original)).toEqual(original);
  });
});

it('saves no way into the points over a question that has steps now', () => {
  const original: ModelWidgetSpec = {
    query: { dimensions: [{ field: 'seller' }], metrics: ['revenue'], filters: [], orderBy: [] },
    display: {
      type: 'table',
      style: { title: 'Vendas' },
      drill: { enabled: true, mode: 'levels', levels: [{ field: 'day' }] },
      points: { by: [{ field: 'day' }] },
    },
  };
  const saved = JSON.parse(
    JSON.stringify(replacingSpec(question(chain, { viz: 'table' }), original)),
  );
  expect(saved.display).toEqual({
    type: 'table',
    style: { title: 'Vendas' },
    drill: { enabled: true, mode: 'none' },
  });
});

describe('the widget editor', () => {
  it('gives the steps back as they came', () => {
    const spec = saveSpec(question(chain)) as ModelWidgetSpec;
    spec.display.style = { labels: { seller: 'Quem', mean: 'Média' } };
    const { model, display, limit } = hydrateModelDraft(spec, 'model');
    expect(modelDraftSpec(model, display, limit)).toEqual(spec);

    const table = saveSpec(question(chain, { viz: 'pivot' })) as PivotWidgetSpec;
    expect(pivotDraftSpec(hydratePivotDraft(table, 'model')).pivot).toEqual(table.pivot);
  });

  it('asks again when a step changes', () => {
    const other = chain.map((step) => (step.kind === 'measure' ? { ...step, id: 'z' } : step));
    expect(querySpecHash(saveSpec(question(other)))).toBe(querySpecHash(saveSpec(question(chain))));
    const fewer = saveSpec(question(chain.slice(0, -2)));
    expect(querySpecHash(fewer)).not.toBe(querySpecHash(saveSpec(question(chain))));
  });
});

describe('on the screen', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('pt-BR');
    useExploreStore.getState().hydrate(question(chain.slice(0, 5)));
    vi.spyOn(formulasApi, 'functions').mockResolvedValue([]);
    vi.spyOn(formulasApi, 'check').mockImplementation(async ({ text }) => ({
      text,
      type: 'number',
      problem: null,
    }));
  });

  function Explorer() {
    const asked = useExploreStore((s) => s.question);
    const catalogs = stageCatalogs(asked, catalog);
    const of = { question: asked, catalogs, dataSourceUlid: null };
    return (
      <>
        <StepAdders {...of} />
        <StepTrail {...of} sourceName="Vendas" />
        <QuestionSummary question={asked} catalog={catalogs[catalogs.length - 1]} />
      </>
    );
  }

  it('summarizes the summary, says of how many rows, and takes the step away again', async () => {
    const user = userEvent.setup();
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Explorer />
      </QueryClientProvider>,
    );
    await user.click(screen.getByRole('button', { name: 'Nova etapa' }));
    await user.click(screen.getByRole('button', { name: 'Resumir' }));
    await user.click(screen.getByRole('combobox', { name: 'Resumir' }));
    expect(screen.queryByRole('option', { name: 'Ticket' })).toBeNull(); // the first step has none
    await user.click(await screen.findByRole('option', { name: 'Receita' }));
    await user.click(screen.getByRole('button', { name: 'Aplicar' }));

    const second = screen.getByRole('list', { name: 'Passos da etapa 2' });
    expect(within(second).getByText('Soma de Receita')).toBeInTheDocument();
    expect(screen.getByText(/Considera só as 10 linhas que a etapa 1 mantém/)).toBeInTheDocument();
    expect(saveSpec(useExploreStore.getState().question)).toMatchObject({
      query: { steps: [{ measures: [{ agg: 'sum', field: 'revenue' }] }] },
    });

    await user.click(screen.getByRole('button', { name: 'Remover a etapa 2' }));
    expect(useExploreStore.getState().question.steps).toHaveLength(5);
    useExploreStore.getState().undo();
    expect(useExploreStore.getState().question.steps).toHaveLength(7);
  });

  it('adds to the step that is chosen', async () => {
    const user = userEvent.setup();
    useExploreStore.getState().hydrate(question(chain));
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Explorer />
      </QueryClientProvider>,
    );
    await user.click(screen.getByRole('button', { name: 'Etapa 1' }));
    await user.click(screen.getByRole('button', { name: 'Coluna' }));
    await user.type(screen.getByLabelText('Nome da coluna'), 'Comissão');
    await user.click(screen.getByText('Campos e funções'));
    await user.click(screen.getByRole('button', { name: 'Total' }));
    await user.type(screen.getByLabelText('Fórmula'), ' * 0.1');
    await user.click(screen.getByRole('button', { name: 'Aplicar' }));
    expect(saveSpec(useExploreStore.getState().question)).toMatchObject({
      query: { columns: [{ name: 'comissao', expression: 'total * 0.1', type: 'number' }] },
    });
  });

  it('opens the formula of a summary with =, as a spreadsheet does', async () => {
    const user = userEvent.setup();
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Explorer />
      </QueryClientProvider>,
    );
    await user.click(screen.getByRole('button', { name: 'Resumir' }));
    await user.keyboard('=');
    const input = await screen.findByRole('textbox', { name: 'Fórmula' });
    await user.type(input, 'sum(total) / count(*)');
    await user.type(screen.getByRole('textbox', { name: 'Nome' }), 'Valor médio');
    await user.click(screen.getByRole('button', { name: 'Aplicar' }));
    const { question: asked } = useExploreStore.getState();
    expect(asked.steps.at(-1)).toMatchObject({
      measure: { name: 'valor_medio', label: 'Valor médio', expression: 'sum(total) / count(*)' },
    });
    const again = decodeQuestion(encodeQuestion(asked));
    expect(again && saveSpec(again)).toEqual(saveSpec(asked));
  });
});
