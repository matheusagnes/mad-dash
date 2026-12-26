import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import ptBR from '@/app/i18n/pt-BR.json';
import { makeModelDataset } from '../../__tests__/model-fixtures';
import { useBuilderStore } from '../../builder-store';
import { DimensionPopover } from './DimensionPopover';

// jsdom has no ResizeObserver; Radix primitives expect one.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
Element.prototype.scrollIntoView ??= () => {};
Element.prototype.hasPointerCapture ??= () => false;
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

const dataset = makeModelDataset();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useBuilderStore.getState().init({ kind: 'model', datasetUlid: dataset.ulid });
});

function addDimension(field: string): string {
  const store = useBuilderStore.getState();
  store.addDimension(field);
  const dimensions = useBuilderStore.getState().draft.model.dimensions;
  return dimensions[dimensions.length - 1].id;
}

describe('DimensionPopover', () => {
  it('offers the periods of a date, and what comes around', async () => {
    const user = userEvent.setup();
    const id = addDimension('order_date');
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    await user.click(screen.getByRole('combobox', { name: ptBR.builder.dimension.bucket }));
    const offered = screen.getAllByRole('option').map((option) => option.textContent);
    expect(offered).toEqual([
      'Sem agrupar',
      'Dia',
      'Semana',
      'Mês',
      'Trimestre',
      'Ano',
      'Dia da semana',
      'Mês do ano',
    ]);
    await user.click(screen.getByRole('option', { name: 'Dia da semana' }));
    expect(useBuilderStore.getState().draft.model.dimensions[0].bucket).toBe('day-of-week');
    expect(document.querySelector('[data-bucket-sample]')).toHaveTextContent('quinta-feira');
  });

  it('has nothing to group in a text', () => {
    const id = addDimension('country');
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    expect(
      screen.queryByRole('combobox', { name: ptBR.builder.dimension.bucket }),
    ).not.toBeInTheDocument();
    // The rest of the popover still renders (label + sort + top-N).
    expect(screen.getByLabelText(ptBR.builder.dimension.label)).toBeInTheDocument();
  });

  it('groups a number by ranges, of a width or automatic', async () => {
    const user = userEvent.setup();
    const id = addDimension('total');
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    await user.click(screen.getByRole('combobox', { name: ptBR.builder.dimension.bucketNumbers }));
    await user.click(screen.getByRole('option', { name: ptBR.builder.dimension.buckets.range }));
    const dimension = () => useBuilderStore.getState().draft.model.dimensions[0];
    expect(dimension()).toMatchObject({ bucket: 'range', step: undefined });
    await user.type(screen.getByLabelText(ptBR.builder.dimension.step), '25');
    expect(dimension().step).toBe(25);
    await user.clear(screen.getByLabelText(ptBR.builder.dimension.step));
    expect(dimension().step).toBeUndefined();
  });

  it('goes back to the dates as they are', async () => {
    const user = userEvent.setup();
    const id = addDimension('order_date');
    useBuilderStore.getState().updateDimension(id, { bucket: 'month' });
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    await user.click(screen.getByRole('combobox', { name: ptBR.builder.dimension.bucket }));
    await user.click(screen.getByRole('option', { name: ptBR.builder.dimension.none }));
    expect(useBuilderStore.getState().draft.model.dimensions[0].bucket).toBeUndefined();
    expect(document.querySelector('[data-bucket-sample]')).not.toBeInTheDocument();
  });

  it('label override writes the dimension label', async () => {
    const user = userEvent.setup();
    const id = addDimension('country');
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    await user.type(screen.getByLabelText(ptBR.builder.dimension.label), 'País');
    expect(useBuilderStore.getState().draft.model.dimensions[0].label).toBe('País');
  });
});
