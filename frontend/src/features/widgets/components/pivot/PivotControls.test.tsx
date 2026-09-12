import { DndContext } from '@dnd-kit/core';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeModelDataset, DATASET_ULID } from '../../__tests__/model-fixtures';
import { draftSpec, useBuilderStore } from '../../builder-store';
import { catalogFromDefinition } from '../../lib/model-fields';
import { BuilderInspector } from '../BuilderInspector';
import { PivotPreferences } from './PivotPreferences';
import { PivotZones } from './PivotZones';

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
const dataset = makeModelDataset();
const catalog = catalogFromDefinition(dataset.definition);
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  useBuilderStore.getState().init({ kind: 'pivot', datasetUlid: DATASET_ULID });
});
function mount() {
  return render(
    <DndContext>
      <PivotZones
        dataset={dataset}
        catalog={catalog}
        activeItem={null}
        activeEntryId={null}
        onAdd={(item, zone) => {
          if (zone === 'values') useBuilderStore.getState().addPivotValue(item.name);
          else useBuilderStore.getState().addPivotAxisField(zone, item.name);
        }}
      />
      <BuilderInspector
        data={<p>Data configuration</p>}
        visual={<PivotPreferences />}
        interactions={<p>Interactions configuration</p>}
      />
    </DndContext>,
  );
}
const actions = (label: string) =>
  screen.getByRole('button', { name: new RegExp(`^Ações de ${label},`) });

it('moves an axis by keyboard, retains its date bucket and restores focus in the destination', async () => {
  const user = userEvent.setup();
  useBuilderStore.getState().addPivotAxisField('rows', 'order_date', 'month');
  mount();
  actions('Order date').focus();
  await user.keyboard('{Enter}');
  screen.getByRole('menuitem', { name: 'Mover para Colunas' }).focus();
  await user.keyboard('{Enter}');
  expect(useBuilderStore.getState().draft.pivot.rows).toHaveLength(0);
  expect(useBuilderStore.getState().draft.pivot.cols[0]).toMatchObject({
    field: 'order_date',
    bucket: 'month',
  });
  await waitFor(() => expect(actions('Order date')).toHaveFocus());
  expect(actions('Order date')).toHaveAccessibleName(/Colunas, posição 1 de 1/);
  act(() => useBuilderStore.getState().undo());
  expect(useBuilderStore.getState().draft.pivot.rows[0]).toMatchObject({
    field: 'order_date',
    bucket: 'month',
  });
});

it('reorders fields, disables the end positions, and sends focus to Add after removal', async () => {
  const user = userEvent.setup();
  useBuilderStore.getState().addPivotAxisField('rows', 'country');
  useBuilderStore.getState().addPivotAxisField('rows', 'active');
  mount();
  await user.click(actions('Country'));
  expect(screen.getByRole('menuitem', { name: 'Mover para cima' })).toHaveAttribute(
    'aria-disabled',
    'true',
  );
  await user.click(screen.getByRole('menuitem', { name: 'Mover para baixo' }));
  expect(useBuilderStore.getState().draft.pivot.rows.map((row) => row.field)).toEqual([
    'active',
    'country',
  ]);
  await waitFor(() => expect(actions('Country')).toHaveFocus());
  await user.click(actions('Country'));
  expect(screen.getByRole('menuitem', { name: 'Mover para baixo' })).toHaveAttribute(
    'aria-disabled',
    'true',
  );
  await user.click(screen.getByRole('menuitem', { name: 'Remover Country' }));
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Adicionar em Linhas' })).toHaveFocus(),
  );
  expect(useBuilderStore.getState().draft.pivot.rows.map((row) => row.field)).toEqual(['active']);
});

it('explains incompatible moves and capacity limits without losing entries', async () => {
  const user = userEvent.setup();
  const store = useBuilderStore.getState();
  store.addPivotAxisField('rows', 'country');
  store.addPivotAxisField('cols', 'active');
  store.addPivotAxisField('cols', 'order_date');
  store.addPivotValue('revenue');
  mount();
  await user.click(actions('Country'));
  expect(screen.getByRole('menuitem', { name: /Mover para Colunas.*Máximo de 2/ })).toHaveAttribute(
    'aria-disabled',
    'true',
  );
  expect(screen.getByRole('menuitem', { name: /Mover para Valores/ })).toHaveAttribute(
    'aria-disabled',
    'true',
  );
  await user.keyboard('{Escape}');
  await user.click(actions('Revenue'));
  expect(screen.getByRole('menuitem', { name: /Mover para Linhas/ })).toHaveAttribute(
    'aria-disabled',
    'true',
  );
  expect(useBuilderStore.getState().draft.pivot.values).toHaveLength(1);
});

it('converts numeric fields between values and axes and supports adding without dragging', async () => {
  const user = userEvent.setup();
  mount();
  await user.click(screen.getByRole('button', { name: 'Adicionar em Valores' }));
  await user.click(screen.getByRole('option', { name: 'Total' }));
  await user.click(actions('Total'));
  await user.click(screen.getByRole('menuitem', { name: 'Mover para Linhas' }));
  expect(useBuilderStore.getState().draft.pivot.values).toHaveLength(0);
  expect(useBuilderStore.getState().draft.pivot.rows[0].field).toBe('total');
});

it('uses keyboard-selectable date grouping and an explicit original-date option', async () => {
  const user = userEvent.setup();
  useBuilderStore.getState().addPivotAxisField('rows', 'order_date');
  mount();
  await user.click(screen.getByRole('button', { name: /Configurar Order date/ }));
  const select = screen.getByRole('combobox');
  select.focus();
  await user.keyboard('{Enter}');
  screen.getByRole('option', { name: 'Mês' }).focus();
  await user.keyboard('{Enter}');
  expect(useBuilderStore.getState().draft.pivot.rows[0].bucket).toBe('month');
  await user.click(screen.getByRole('combobox'));
  await user.click(screen.getByRole('option', { name: 'Datas originais (sem agrupar)' }));
  expect(useBuilderStore.getState().draft.pivot.rows[0].bucket).toBeUndefined();
});

it('keeps visual preferences across inspector tabs, writes the spec and supports undo', async () => {
  const user = userEvent.setup();
  mount();
  const inspector = screen.getByRole('complementary');
  await user.click(within(inspector).getByRole('tab', { name: 'Visual' }));
  const option = screen.getByRole('switch', { name: 'Totais de linha' });
  expect(option).toHaveAccessibleDescription(/total de cada linha/);
  expect(screen.getByText(/Adicione pelo menos dois campos/)).toBeVisible();
  await user.click(option);
  await user.click(within(inspector).getByRole('tab', { name: 'Interações' }));
  await user.click(within(inspector).getByRole('tab', { name: 'Visual' }));
  expect(screen.getByRole('switch', { name: 'Totais de linha' })).not.toBeChecked();
  expect(draftSpec(useBuilderStore.getState().draft, 'pivot')).toMatchObject({
    pivot: { options: { rowTotals: false } },
  });
  act(() => useBuilderStore.getState().undo());
  expect(screen.getByRole('switch', { name: 'Totais de linha' })).toBeChecked();
});
