import { DndContext } from '@dnd-kit/core';
import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { DATASET_ULID, makeModelDataset } from '../../__tests__/model-fixtures';
import { draftSpec, useBuilderStore } from '../../builder-store';
import { catalogFromDefinition } from '../../lib/model-fields';
import { ModelWells } from '../model/ModelWells';

const dataset = makeModelDataset();
const store = () => useBuilderStore.getState();
const saved = () => draftSpec(store().draft, 'model').query.calculations;

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  store().init({ kind: 'model', datasetUlid: DATASET_ULID });
});

function open() {
  render(
    <DndContext>
      <ModelWells
        dataset={dataset}
        catalog={catalogFromDefinition(dataset.definition)}
        activeItem={null}
        onAdd={() => {}}
      />
    </DndContext>,
  );
  return userEvent.setup();
}

async function choose(user: ReturnType<typeof userEvent.setup>, field: string, option: string) {
  await user.click(screen.getByRole('combobox', { name: field }));
  await user.click(await screen.findByRole('option', { name: option }));
}

const section = () => screen.getByRole('region', { name: 'Cálculos' });

describe('calculations of a question', () => {
  it('waits for a metric', () => {
    open();
    expect(within(section()).getByRole('button', { name: 'Adicionar cálculo' })).toBeDisabled();
    expect(section()).toHaveTextContent('Escolha uma métrica');
  });

  it('compares with last year, and names it in the language of the person', async () => {
    store().addDimension('order_date', { bucket: 'month' });
    store().addModelMetric('revenue');
    const user = open();
    await user.click(screen.getByRole('button', { name: 'Adicionar cálculo' }));
    await choose(user, 'O que calcular', 'Quanto mudou, em %');
    await choose(user, 'Comparar com', 'O mesmo período do ano anterior');
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Adicionar cálculo' }),
    );
    expect(saved()).toEqual([
      {
        name: 'revenue_change_percent',
        label: 'Revenue · % sobre ano anterior',
        metric: 'revenue',
        kind: 'change_percent',
        back: 1,
        unit: 'year',
      },
    ]);
    expect(section()).toHaveTextContent('Revenue · % sobre ano anterior');
  });

  it('says what is missing to accumulate, and does not add it', async () => {
    store().addModelMetric('revenue');
    const user = open();
    await user.click(screen.getByRole('button', { name: 'Adicionar cálculo' }));
    await choose(user, 'O que calcular', 'Acumulado');
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByRole('alert')).toHaveTextContent('Agrupe por uma data');
    expect(within(dialog).getByRole('button', { name: 'Adicionar cálculo' })).toBeDisabled();
  });

  it('tells which one the question no longer fits, and goes away with its metric', async () => {
    store().addDimension('order_date', { bucket: 'month' });
    store().addModelMetric('revenue');
    store().setModelCalculations([
      { name: 'so_far', label: 'Acumulado', metric: 'revenue', kind: 'running_total' },
    ]);
    store().setModelOrderBy([{ ref: 'so_far', dir: 'desc' }]);
    open();
    expect(within(section()).queryByRole('alert')).toBeNull();
    act(() => store().removeDimension(store().draft.model.dimensions[0].id));
    expect(within(section()).getByRole('alert')).toHaveTextContent('Agrupe por uma data');
    act(() => store().removeModelMetric(store().draft.model.metrics[0].id));
    expect(saved()).toBeUndefined();
    expect(store().draft.model.orderBy).toEqual([]);
  });
});
