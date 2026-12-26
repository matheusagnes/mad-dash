import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render as renderPlain, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactElement } from 'react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ApiError } from '@/lib/http';
import { datasetsApi } from '../api';
import { NamedMetricModal } from '../components/NamedMetricModal';
import { useModelStore } from '../model-store';
import type { AggregatedMetric, MetricFilter } from '../types';
import { makeDataset, makeDefinition } from './fixtures';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
const preview = vi.spyOn(datasetsApi, 'preview');
afterEach(() => preview.mockReset());

const render = (element: ReactElement) =>
  renderPlain(<QueryClientProvider client={new QueryClient()}>{element}</QueryClientProvider>);

const saved = () => useModelStore.getState().definition.metrics[0] as AggregatedMetric;

function editMetric(filter: MetricFilter[]) {
  const metric: AggregatedMetric = {
    name: 'revenue',
    label: 'Receita',
    agg: 'sum',
    field: 'total',
    filter,
  };
  useModelStore
    .getState()
    .init({ dataset: makeDataset({ definition: makeDefinition({ metrics: [metric] }) }) });
  const close = vi.fn();
  render(<NamedMetricModal open onOpenChange={close} initial={metric} />);
  return close;
}

it('writes a metric as a duration, and with a text around it', async () => {
  editMetric([]);
  const user = userEvent.setup();
  await user.selectOptions(screen.getByRole('combobox', { name: 'Formato do número' }), 'duration');
  await user.selectOptions(screen.getByRole('combobox', { name: 'O número está em' }), 'minutos');
  await user.type(screen.getByLabelText('Texto antes'), '~');
  await user.click(screen.getByRole('button', { name: 'Salvar métrica' }));
  expect(saved()).toMatchObject({
    semanticType: 'duration',
    formatOptions: { unit: 'minutes', prefix: '~' },
  });
});

it('takes a segment as a condition, and keeps what the metric means', async () => {
  const metric: AggregatedMetric = {
    name: 'revenue',
    label: 'Receita',
    description: 'Sem os cancelados.',
    agg: 'sum',
    field: 'total',
  };
  const segment = {
    name: 'active',
    label: 'Clientes ativos',
    filter: [{ field: 'country', op: '=' as const, value: 'BR' }],
  };
  useModelStore.getState().init({
    dataset: makeDataset({
      definition: makeDefinition({ metrics: [metric], segments: [segment] }),
    }),
  });
  render(<NamedMetricModal open onOpenChange={vi.fn()} initial={metric} />);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Adicionar condição' }));
  await user.selectOptions(screen.getByRole('combobox', { name: 'Campo do filtro' }), [
    'Clientes ativos',
  ]);
  expect(screen.queryByRole('combobox', { name: 'Operador' })).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Salvar métrica' }));
  expect(saved()).toEqual({ ...metric, filter: [{ segment: 'active' }] });
});

describe('Metric conditions', () => {
  it('preserves list values and comma-containing strings when an existing metric is edited', async () => {
    const close = editMetric([{ field: 'country', op: 'in', value: ['São Paulo, SP', 'RJ'] }]);
    expect(screen.getByRole('combobox', { name: 'Operador' })).toHaveValue('in');
    expect(screen.getByRole('textbox', { name: 'Valor 1 da condição 1' })).toHaveValue(
      'São Paulo, SP',
    );
    expect(screen.getByRole('textbox', { name: 'Valor 2 da condição 1' })).toHaveValue('RJ');
    await userEvent.setup().click(screen.getByRole('button', { name: 'Salvar métrica' }));
    expect(close).toHaveBeenCalledWith(false);
    expect(saved().filter?.[0]).toMatchObject({ value: ['São Paulo, SP', 'RJ'] });
  });

  it('changes a scalar condition to a list and then to a valueless check without stale values', async () => {
    editMetric([{ field: 'country', op: '=', value: 'BR' }]);
    const user = userEvent.setup();
    await user.selectOptions(screen.getByRole('combobox', { name: 'Operador' }), 'not_in');
    expect(screen.getByRole('textbox', { name: 'Valor 1 da condição 1' })).toHaveValue('BR');
    await user.click(screen.getByRole('button', { name: 'Adicionar valor' }));
    await user.type(screen.getByRole('textbox', { name: 'Valor 2 da condição 1' }), 'US');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Operador' }), 'is_null');
    expect(screen.queryByRole('textbox', { name: /Valor/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Salvar métrica' }));
    expect(saved().filter?.[0]).toMatchObject({
      field: 'country',
      op: 'is_null',
    });
    expect(saved().filter?.[0]).toHaveProperty('value', undefined);
  });

  it('preserves numeric range bounds when saving without changing them', async () => {
    const close = editMetric([{ field: 'total', op: 'between', value: [10, 20] }]);
    expect(screen.getByRole('textbox', { name: 'Valor 1 da condição 1' })).toHaveValue('10');
    expect(screen.getByRole('textbox', { name: 'Valor 2 da condição 1' })).toHaveValue('20');
    await userEvent.setup().click(screen.getByRole('button', { name: 'Salvar métrica' }));
    expect(close).toHaveBeenCalledWith(false);
    expect(saved().filter?.[0]).toMatchObject({ value: [10, 20] });
  });

  it('rejects an empty list rather than silently changing it to a scalar', async () => {
    const close = editMetric([{ field: 'country', op: 'in', value: ['BR'] }]);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Remover valor 1' }));
    await user.click(screen.getByRole('button', { name: 'Salvar métrica' }));
    expect(screen.getByRole('alert')).toBeVisible();
    expect(close).not.toHaveBeenCalled();
  });
});

describe('A percentile', () => {
  it('asks for a number between 0 and 100', async () => {
    const close = editMetric([]);
    const user = userEvent.setup();
    await user.selectOptions(screen.getByRole('combobox', { name: 'Agregação' }), 'percentile');
    const input = screen.getByRole('spinbutton', { name: 'Percentil' });
    await user.clear(input);
    await user.type(input, '100');
    await user.click(screen.getByRole('button', { name: 'Salvar métrica' }));
    expect(screen.getByRole('alert')).toHaveTextContent('entre 0 e 100');
    expect(close).not.toHaveBeenCalled();
    await user.clear(input);
    await user.type(input, '95');
    await user.click(screen.getByRole('button', { name: 'Salvar métrica' }));
    expect(saved()).toMatchObject({ agg: 'percentile', percentile: 95 });
  });
});

describe('A metric calculated with others', () => {
  const revenue: AggregatedMetric = {
    name: 'revenue',
    label: 'Receita',
    agg: 'sum',
    field: 'total',
  };

  function create() {
    useModelStore
      .getState()
      .init({ dataset: makeDataset({ definition: makeDefinition({ metrics: [revenue] }) }) });
    render(<NamedMetricModal open onOpenChange={vi.fn()} initial={null} />);
  }

  it('is made with buttons, shows its value and is saved with its format', async () => {
    preview.mockResolvedValue({
      data: { columns: ['-'], rows: [['0.25']] },
      meta: { columns: [{ ref: 'metric', label: '-', format: { kind: 'percent', noSum: true } }] },
    });
    create();
    const user = userEvent.setup();
    await user.click(screen.getByRole('radio', { name: /Calcular com outras métricas/ }));
    await user.click(screen.getByRole('button', { name: 'Receita' }));
    await user.click(screen.getByRole('button', { name: 'Dividir' }));
    await user.click(screen.getByRole('button', { name: 'total de tudo' }));
    await user.click(screen.getByRole('button', { name: 'Receita' }));
    expect(screen.getByRole('textbox', { name: 'Cálculo' })).toHaveValue(
      'revenue / total(revenue)',
    );
    await user.selectOptions(
      screen.getByRole('combobox', { name: 'Formato do número' }),
      'percent',
    );
    expect(await screen.findByText(/^25/)).toBeVisible();
    const [, query, definition] = preview.mock.lastCall!;
    expect(query.metrics).toEqual(['metric']);
    expect(definition?.metrics).toHaveLength(2);

    await user.type(screen.getByRole('textbox', { name: 'Nome' }), 'share');
    await user.type(screen.getByRole('textbox', { name: 'Rótulo' }), 'Participação');
    await user.click(screen.getByRole('button', { name: 'Adicionar métrica' }));
    expect(useModelStore.getState().definition.metrics[1]).toEqual({
      name: 'share',
      label: 'Participação',
      expression: 'revenue / total(revenue)',
      semanticType: 'percent',
      formatOptions: {},
    });
  });

  it('says in plain words what is wrong with the calculation', async () => {
    preview.mockRejectedValue(
      new ApiError(422, 'dataset.invalid_expression', 'Circular…', { path: 'a → b → a' }),
    );
    create();
    const user = userEvent.setup();
    await user.click(screen.getByRole('radio', { name: /Calcular com outras métricas/ }));
    await user.type(screen.getByRole('textbox', { name: 'Cálculo' }), 'revenue + 1');
    await waitFor(() =>
      expect(screen.getByRole('status')).toHaveTextContent(
        'A métrica volta para ela mesma: a → b → a.',
      ),
    );
  });
});
