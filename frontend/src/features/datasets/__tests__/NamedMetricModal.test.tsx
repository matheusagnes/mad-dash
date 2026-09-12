import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { NamedMetricModal } from '../components/NamedMetricModal';
import { useModelStore } from '../model-store';
import type { MetricFilter, NamedMetric } from '../types';
import { makeDataset, makeDefinition } from './fixtures';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function editMetric(filter: MetricFilter[]) {
  const metric: NamedMetric = {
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
    expect(useModelStore.getState().definition.metrics[0].filter?.[0].value).toEqual([
      'São Paulo, SP',
      'RJ',
    ]);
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
    expect(useModelStore.getState().definition.metrics[0].filter?.[0]).toMatchObject({
      field: 'country',
      op: 'is_null',
    });
    expect(useModelStore.getState().definition.metrics[0].filter?.[0].value).toBeUndefined();
  });

  it('preserves numeric range bounds when saving without changing them', async () => {
    const close = editMetric([{ field: 'total', op: 'between', value: [10, 20] }]);
    expect(screen.getByRole('textbox', { name: 'Valor 1 da condição 1' })).toHaveValue('10');
    expect(screen.getByRole('textbox', { name: 'Valor 2 da condição 1' })).toHaveValue('20');
    await userEvent.setup().click(screen.getByRole('button', { name: 'Salvar métrica' }));
    expect(close).toHaveBeenCalledWith(false);
    expect(useModelStore.getState().definition.metrics[0].filter?.[0].value).toEqual([10, 20]);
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
