/** Another source in the question: on the screen, in the link and in what is saved. */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { datasetsApi } from '@/features/datasets/api';
import type { Dataset } from '@/features/datasets/types';
import { datasourcesApi } from '@/features/datasources/api';
import { widgetsApi } from '@/features/widgets/api';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import type { ModelWidgetSpec, PivotWidgetSpec, Widget } from '@/features/widgets/types';
import { exploreApi } from '../api';
import { StepAdders } from '../components/StepAdders';
import { StepTrail } from '../components/StepTrail';
import { questionFromWidget } from '../lib/from-widget';
import { isQuestionRunnable, saveSpec, stageSpec } from '../lib/question-spec';
import { widgetPayloadFor } from '../lib/save';
import { joinName, sourceKey, stageCatalogs } from '../lib/stages';
import { decodeQuestion, encodeQuestion } from '../lib/url-state';
import { vizAccepts } from '../lib/viz-compat';
import { useStageCatalogs } from '../queries';
import { useExploreStore } from '../store';
import { emptySource, type ExploreQuestion, type ExploreStep } from '../types';

vi.stubGlobal(
  'ResizeObserver',
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

const role = vi.hoisted(() => ({ current: 'editor' }));
vi.mock('@/features/organizations/queries', () => ({
  useCurrentRole: () => ({ role: role.current }),
}));

const catalog: CatalogItem[] = [
  { kind: 'metric', name: 'revenue', label: 'Receita', type: 'number', origin: '__metrics__' },
  { kind: 'field', name: 'customer_id', label: 'Cliente', type: 'number', origin: 'orders' },
];
const customers = {
  name: 'Clientes',
  dataSource: 'shop',
  fields: [
    { name: 'id', label: 'Código', type: 'number' as const },
    { name: 'city', label: 'Cidade', type: 'string' as const },
  ],
};
const join: ExploreStep = {
  id: 'j',
  kind: 'join',
  join: {
    name: 'clientes',
    label: 'Clientes',
    type: 'left',
    source: { model: 'customers' },
    on: [{ left: 'customer_id', op: '=', right: 'id' }],
  },
};
const byCity: ExploreStep[] = [
  join,
  { id: 'g', kind: 'group', field: 'clientes__city' },
  { id: 'a', kind: 'aggregate', metric: 'revenue' },
];
const question = (steps: ExploreStep[], rest: Partial<ExploreQuestion> = {}): ExploreQuestion => ({
  source: { ...emptySource(), datasetUlid: 'orders' },
  steps,
  viz: 'table',
  ...rest,
});
const saved = (rest: Partial<ExploreQuestion> = {}, steps: ExploreStep[] = []) =>
  question(steps, {
    source: { ...emptySource(), kind: 'question', dataSourceUlid: 'shop', questionUlid: 'w9' },
    ...rest,
  });

describe('a join', () => {
  it('is in the spec, and comes back from the link and from the saved widget', () => {
    const spec = saveSpec(question(byCity)) as ModelWidgetSpec;
    expect(spec.query.joins).toEqual([join.kind === 'join' && join.join]);
    const again = decodeQuestion(encodeQuestion(question(byCity)));
    expect(again && saveSpec(again)).toEqual(spec);

    let n = 0;
    for (const viz of ['table', 'pivot'] as const) {
      const written = saveSpec(question(byCity, { viz }));
      const widget = { ulid: 'w', dataset: { ulid: 'orders', name: 'x' }, spec: written } as Widget;
      const opened = questionFromWidget(widget, () => `n${++n}`);
      expect(opened && saveSpec(opened)).toEqual(written);
    }
  });

  it('gives its fields to the step, with the names that the server gives them', () => {
    const [names] = stageCatalogs(question([join]), catalog, {
      [sourceKey({ model: 'customers' })]: customers.fields,
    });
    expect(names.at(-1)).toMatchObject({ name: 'clientes__city', label: 'Cidade (Clientes)' });
  });

  it('has a name of its own in the whole chain', () => {
    const steps: ExploreStep[] = [join, { id: 'n', kind: 'next' }];
    expect(joinName('Clientes', steps)).toBe('clientes_2');
    expect(joinName('São Paulo — 2025', steps)).toBe('sao_paulo_2025');
    expect(joinName('a'.repeat(23) + ' b', steps)).toBe('a'.repeat(23));
  });
});

describe('the answer to a saved question', () => {
  it('is kept whole until somebody summarizes it', () => {
    const all = saved();
    expect(isQuestionRunnable(all)).toBe(true);
    const columns = [
      { name: 'city', type: 'string' as const },
      { name: 'revenue', type: 'number' as const },
    ];
    expect(vizAccepts('bar', all, columns).ok).toBe(true);
    expect((saveSpec(all) as ModelWidgetSpec).query.source).toEqual({ widget: 'w9' });
    expect(widgetPayloadFor(all, 'x', null)).toMatchObject({ dataSourceUlid: 'shop' });
    expect(widgetPayloadFor(all, 'x', null)).not.toHaveProperty('datasetUlid');
  });

  it('is what the first step reads, and comes back from the link and from the widget', () => {
    const steps: ExploreStep[] = [
      { id: 'n', kind: 'next' },
      { id: 'g', kind: 'group', field: 'city' },
      {
        id: 'm',
        kind: 'measure',
        measure: { name: 'n', label: 'N', agg: 'count', field: '*' },
      },
    ];
    let n = 0;
    for (const viz of ['table', 'pivot'] as const) {
      const asked = saved({ viz }, steps);
      const spec = saveSpec(asked);
      const widget = { ulid: 'w', dataset: null, dataSource: { ulid: 'shop' }, spec } as Widget;
      const opened = questionFromWidget(widget, () => `n${++n}`);
      expect(opened?.source).toEqual(asked.source);
      expect(opened && saveSpec(opened)).toEqual(spec);
      expect(decodeQuestion(encodeQuestion(asked))?.source).toEqual(asked.source);
    }
    const pivot = saveSpec(saved({ viz: 'pivot' }, steps)) as PivotWidgetSpec;
    expect(pivot.pivot.from?.source).toEqual({ widget: 'w9' });
    expect(stageSpec(saved({}, steps), 0).query.source).toEqual({ widget: 'w9' });
  });
});

describe('on the screen', () => {
  beforeEach(async () => {
    vi.clearAllMocks();
    await i18n.changeLanguage('pt-BR');
    role.current = 'editor';
    useExploreStore
      .getState()
      .hydrate(question([{ id: 'a', kind: 'aggregate', metric: 'revenue' }]));
    vi.spyOn(exploreApi, 'joins').mockResolvedValue([
      {
        source: { model: 'customers' },
        name: 'Clientes',
        on: [{ left: 'customer_id', op: '=', right: 'id' }],
        repeats: true,
      },
    ]);
    vi.spyOn(exploreApi, 'source').mockResolvedValue(customers);
    vi.spyOn(datasetsApi, 'list').mockResolvedValue([
      { ulid: 'elsewhere', name: 'De outra conexão', dataSource: { ulid: 'other' } },
    ] as Dataset[]);
    vi.spyOn(widgetsApi, 'list').mockResolvedValue({ widgets: [], meta: {} as never });
    vi.spyOn(datasourcesApi, 'schema').mockResolvedValue({
      schema: { tables: [{ name: 'refunds', columns: [] }] },
    } as never);
  });

  function Explorer() {
    const asked = useExploreStore((s) => s.question);
    const catalogs = useStageCatalogs(asked, { items: catalog, dataSourceUlid: 'shop' });
    const of = { question: asked, catalogs, dataSourceUlid: 'shop' };
    return (
      <>
        <StepAdders {...of} />
        <StepTrail {...of} sourceName="Pedidos" />
      </>
    );
  }
  const show = () =>
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Explorer />
      </QueryClientProvider>,
    );

  it('takes a suggested one with the keyboard, before the other steps, and groups by it', async () => {
    const user = userEvent.setup();
    show();
    await user.click(screen.getByRole('button', { name: 'Juntar' }));
    await screen.findByRole('option', { name: /Clientes/ });
    expect(screen.getByRole('option', { name: 'refunds' })).toBeInTheDocument();
    expect(screen.queryByRole('option', { name: 'De outra conexão' })).toBeNull();
    await user.type(screen.getByRole('combobox'), 'cli{Enter}');

    const form = screen.getByRole('dialog', { name: 'Juntar' });
    await within(form).findByText(/mais de uma linha de Clientes/);
    expect(within(form).getByRole('combobox', { name: /Campo da pergunta/ })).toHaveTextContent(
      'Cliente',
    );
    await user.click(within(form).getByRole('button', { name: 'Aplicar' }));

    const [first] = useExploreStore.getState().question.steps;
    expect(first).toMatchObject({ kind: 'join', join: { name: 'clientes', type: 'left' } });
    await user.click(screen.getByRole('button', { name: 'Agrupar' }));
    await user.click(screen.getByRole('combobox', { name: 'Agrupar por' }));
    await user.click(await screen.findByRole('option', { name: 'Cidade (Clientes)' }));
    await user.click(screen.getByRole('button', { name: 'Aplicar' }));
    expect(screen.getByText('Por Cidade (Clientes)')).toBeInTheDocument();
  });

  it('compares with a formula, and does not offer the tables to whoever only reads', async () => {
    role.current = 'viewer';
    const user = userEvent.setup();
    show();
    await user.click(screen.getByRole('button', { name: 'Juntar' }));
    await user.click(await screen.findByRole('option', { name: /Clientes/ }));
    await user.click(await screen.findByRole('combobox', { name: /Campo da pergunta/ }));
    await user.click(await screen.findByRole('option', { name: 'Escrever uma fórmula…' }));
    const left = screen.getByRole('textbox', { name: /Campo da pergunta/ });
    expect(left).toHaveValue('customer_id');
    await user.type(left, ' + 1');
    await user.click(screen.getByRole('button', { name: 'Aplicar' }));
    expect(useExploreStore.getState().question.steps[0]).toMatchObject({
      join: { on: [{ left: 'customer_id + 1', op: '=', right: 'id' }] },
    });
    expect(datasourcesApi.schema).not.toHaveBeenCalled();
  });
});
