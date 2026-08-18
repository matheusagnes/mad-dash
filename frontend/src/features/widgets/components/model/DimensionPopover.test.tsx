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
  it('shows the bucket segmented control ONLY for date fields', () => {
    const id = addDimension('order_date');
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    const group = screen.getByRole('radiogroup', {
      name: ptBR.builder.dimension.bucket,
    });
    for (const bucket of ['day', 'week', 'month', 'quarter', 'year']) {
      expect(group.querySelector(`[data-bucket="${bucket}"]`)).toBeInTheDocument();
    }
  });

  it('has no bucket control for a string field', () => {
    const id = addDimension('country');
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    expect(
      screen.queryByRole('radiogroup', { name: ptBR.builder.dimension.bucket }),
    ).not.toBeInTheDocument();
    // The rest of the popover still renders (label + sort + top-N).
    expect(screen.getByLabelText(ptBR.builder.dimension.label)).toBeInTheDocument();
  });

  it('picking a bucket writes the draft and renders the live sample label', async () => {
    const user = userEvent.setup();
    const id = addDimension('order_date');
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    await user.click(screen.getByRole('radio', { name: ptBR.builder.dimension.buckets.month }));
    expect(useBuilderStore.getState().draft.model.dimensions[0].bucket).toBe('month');

    const sample = document.querySelector('[data-bucket-sample]');
    expect(sample).toBeInTheDocument();
    expect(sample?.textContent).toContain('2026'); // "ex.: mar/2026"
  });

  it('clicking the active bucket clears it (back to raw dates)', async () => {
    const user = userEvent.setup();
    const id = addDimension('order_date');
    useBuilderStore.getState().updateDimension(id, { bucket: 'month' });
    render(<DimensionPopover dimensionId={id} dataset={dataset} defaultOpen />);

    const month = screen.getByRole('radio', { name: ptBR.builder.dimension.buckets.month });
    expect(month).toHaveAttribute('aria-checked', 'true');
    await user.click(month);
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
