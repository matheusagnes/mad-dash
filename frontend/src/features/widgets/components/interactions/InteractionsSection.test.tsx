// Interactions accordion: the radio-cards write display.drill on the builder
// draft (Tier B — store-level effects are covered in builder-store.test.ts).
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import '@/app/i18n';
import i18n from '@/app/i18n';
import type { DatasetDefinition } from '@/features/datasets/types';
import { useBuilderStore } from '../../builder-store';
import { catalogFromDefinition } from '../../lib/model-fields';
import { hydrateModelDraft, modelDraftSpec } from '../../lib/model-spec';
import { InteractionsSection } from './InteractionsSection';

beforeEach(async () => {
  await i18n.changeLanguage('en');
  useBuilderStore.getState().init({ kind: 'model', datasetUlid: 'dst_1' });
});

describe('InteractionsSection', () => {
  it('enables filter mode via the radio-card and turns it off again', async () => {
    const user = userEvent.setup();
    render(<InteractionsSection kind="model" dimensionRefs={['country']} />);

    expect(screen.getByRole('radio', { name: /off/i })).toHaveAttribute('aria-checked', 'true');

    await user.click(screen.getByRole('radio', { name: /filter this dashboard/i }));
    expect(useBuilderStore.getState().draft.display.drill).toEqual({
      enabled: true,
      mode: 'filter',
    });

    await user.click(screen.getByRole('radio', { name: /off/i }));
    expect(useBuilderStore.getState().draft.display.drill).toBeUndefined();
  });

  it('previews the emitted dimension keys in natural language', () => {
    render(<InteractionsSection kind="model" dimensionRefs={['country', 'status']} />);
    expect(
      screen.getByText('Clicking a data point filters the dashboard by country, status.'),
    ).toBeInTheDocument();
  });

  it('disables everything but Off while the widget has no dimensions', () => {
    render(<InteractionsSection kind="model" dimensionRefs={[]} />);
    expect(
      screen.getByText('Add at least one dimension to enable drill-down.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: /filter this dashboard/i })).toBeDisabled();
  });
});

const catalog = catalogFromDefinition({
  fields: [
    { name: 'state', label: 'State', type: 'string' },
    { name: 'day', label: 'Day', type: 'date' },
  ],
  metrics: [{ name: 'revenue', label: 'Revenue', agg: 'sum', field: 'day' }],
} as unknown as DatasetDefinition);

describe('what a click opens', () => {
  const display = () => useBuilderStore.getState().draft.display;
  const section = () =>
    render(
      <InteractionsSection
        kind="model"
        dimensionRefs={['state']}
        metricRefs={['revenue']}
        catalog={catalog}
      />,
    );
  const pick = async (list: string, field: string) => {
    await userEvent.click(screen.getByRole('combobox', { name: `Add to ${list}` }));
    await userEvent.click(screen.getByRole('option', { name: field }));
  };

  it('puts levels in an order, with a period for a date', async () => {
    section();
    await userEvent.click(screen.getByRole('radio', { name: /go down level by level/i }));
    await pick('Levels', 'State');
    await pick('Levels', 'Day');
    await userEvent.selectOptions(screen.getByLabelText('Period of Day'), 'quarter');
    await userEvent.click(screen.getByRole('button', { name: 'Move Day up' }));
    expect(display().drill).toMatchObject({
      mode: 'levels',
      levels: [{ field: 'day', bucket: 'quarter' }, { field: 'state' }],
    });
  });

  it('gives one column a click of its own, and keeps it when the card has none', async () => {
    section();
    await userEvent.selectOptions(screen.getByLabelText('Click on Revenue'), 'filter');
    const columns = { revenue: { enabled: true, emit: [{ from: 'state' }], mode: 'filter' } };
    expect(display().drill).toEqual({ enabled: true, mode: 'none', columns });
    await userEvent.click(screen.getByRole('radio', { name: /open a url/i }));
    await userEvent.click(screen.getByRole('radio', { name: /off/i }));
    expect(display().drill).toEqual({ enabled: true, mode: 'none', columns });
    // Only a table has columns.
    useBuilderStore.getState().setDisplayType('bar');
    expect(display().drill?.columns).toBeUndefined();
  });

  it('opens nothing outside before the author says what', async () => {
    section();
    await userEvent.click(screen.getByLabelText(/break down by another field/i));
    expect(screen.getByText(/choose the fields above/i)).toBeInTheDocument();
    await pick('Break down by', 'State');
    expect(screen.queryByText(/choose the fields above/i)).not.toBeInTheDocument();
    expect(display().points).toEqual({ by: [{ field: 'state' }], outside: ['by'] });
    // It is saved with the card, and read back.
    const spec = modelDraftSpec(useBuilderStore.getState().draft.model, display(), null);
    expect(spec.display.points).toEqual(display().points);
    expect(hydrateModelDraft(spec, 'dst_1').display.points).toEqual(display().points);
    await userEvent.click(screen.getByLabelText(/break down by another field/i));
    await userEvent.click(screen.getByRole('button', { name: 'Remove State' }));
    expect(display().points).toBeUndefined();
  });

  it('offers nothing of the model for a question in steps, and saves none of it', () => {
    const drill = { enabled: true, mode: 'levels' as const, levels: [{ field: 'state' }] };
    const points = { by: [{ field: 'state' }] };
    const written = { steps: [{}] };
    render(<InteractionsSection kind="model" dimensionRefs={['x']} catalog={catalog} isInSteps />);
    expect(screen.queryByRole('radio', { name: /go down/i })).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/break down by another field/i)).not.toBeInTheDocument();
    const model = { ...useBuilderStore.getState().draft.model, written };
    const { display: saved } = modelDraftSpec(
      model,
      { type: 'bar', style: {}, drill, points },
      null,
    );
    expect(saved).toEqual({ type: 'bar', style: {}, drill: { enabled: true, mode: 'none' } });
  });
});
