import { act, fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import type { Dataset } from '@/features/datasets/types';
import type { Goal } from '@/features/goals/api';
import { draftSpec, isModelRunnable, useBuilderStore } from '../../builder-store';
import { querySpecHash } from '../../lib/spec-hash';
import { PeriodGoalPanel } from './PeriodGoalPanel';

const goals = vi.hoisted((): Goal[] => [
  {
    ulid: 'g1',
    name: 'Meta do time',
    metric: 'revenue',
    metricLabel: 'Revenue',
    field: 'paid_at',
    kind: 'reach',
    by: null,
    dataset: { ulid: 'sales', name: 'Vendas' },
    canEdit: true,
    updatedAt: null,
  },
]);
vi.mock('@/features/goals/api', async (original) => ({
  ...(await original<typeof import('@/features/goals/api')>()),
  useGoals: () => ({ data: goals }),
}));

const store = () => useBuilderStore.getState();
const goal = { field: 'paid_at', from: '2026-08-01', to: '2026-08-31', target: 250 };
const dataset = {
  definition: {
    fields: [
      { name: 'created_at', label: 'Created', type: 'date' },
      { name: 'paid_at', label: 'Paid', type: 'datetime' },
      { name: 'total', type: 'number' },
    ],
  },
} as Dataset;

beforeEach(async () => {
  await i18n.changeLanguage('en');
  store().init({ kind: 'model', datasetUlid: 'sales' });
  store().addModelMetric('revenue');
});

describe('period goal workflow', () => {
  it('validates the form and preserves chosen date, target and period across save hydration and undo', () => {
    render(<PeriodGoalPanel dataset={dataset} />);
    fireEvent.click(screen.getByRole('button', { name: 'Set a period goal' }));
    fireEvent.change(screen.getByLabelText('Date defining the period'), {
      target: { value: 'paid_at' },
    });
    fireEvent.change(screen.getByLabelText('Goal start'), { target: { value: goal.from } });
    fireEvent.change(screen.getByLabelText('Goal end'), { target: { value: '2026-07-31' } });
    fireEvent.change(screen.getByLabelText('Goal amount'), { target: { value: '250' } });
    expect(screen.getByRole('button', { name: 'Apply goal' })).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Goal end'), { target: { value: goal.to } });
    fireEvent.click(screen.getByRole('button', { name: 'Apply goal' }));
    const spec = draftSpec(store().draft, 'model');
    expect(spec.goal).toEqual(goal);
    expect(spec.display.type).toBe('gauge');
    act(() => store().init({ kind: 'model', datasetUlid: 'sales', spec, widgetUlid: 'saved' }));
    expect(screen.getByLabelText('Date defining the period')).toHaveValue('paid_at');
    expect(screen.getByLabelText('Goal amount')).toHaveValue(250);
    fireEvent.click(screen.getByRole('button', { name: 'Remove goal and period' }));
    expect(draftSpec(store().draft, 'model').goal).toBeUndefined();
    expect(querySpecHash(draftSpec(store().draft, 'model'))).not.toBe(querySpecHash(spec));
    act(() => store().undo());
    expect(screen.getByLabelText('Goal end')).toHaveValue(goal.to);
    expect(store().draft.model.goal).toEqual(goal);
  });

  it('follows the calendar with a goal of the organization', () => {
    render(<PeriodGoalPanel dataset={dataset} />);
    fireEvent.click(screen.getByRole('button', { name: 'Set a period goal' }));
    fireEvent.change(screen.getByLabelText('Where the goal comes from'), {
      target: { value: 'g1' },
    });
    expect(screen.queryByLabelText('Goal amount')).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Period'), { target: { value: 'year' } });
    fireEvent.click(screen.getByRole('button', { name: 'Apply goal' }));
    const spec = draftSpec(store().draft, 'model');
    expect(spec.goal).toEqual({ set: 'g1', unit: 'year' });
    act(() => store().init({ kind: 'model', datasetUlid: 'sales', spec, widgetUlid: 'saved' }));
    expect(screen.getByLabelText('Period')).toHaveValue('year');
  });

  it('invalidates preview when grouped and clears an old goal when selecting another model, with undo', () => {
    store().setPeriodGoal(goal);
    store().addDimension('country');
    expect(isModelRunnable(store().draft.model)).toBe(false);
    render(<PeriodGoalPanel dataset={dataset} />);
    expect(screen.getByRole('button', { name: 'Apply goal' })).toBeDisabled();
    act(() => store().setDataset('other'));
    expect(store().draft.model.goal).toBeUndefined();
    act(() => store().undo());
    expect(store().draft.model.goal).toEqual(goal);
  });

  it('keeps missing date fields visible and requires an explicit replacement', () => {
    store().setPeriodGoal({ ...goal, field: 'deleted_date' });
    render(<PeriodGoalPanel dataset={dataset} />);
    expect(screen.getByLabelText('Date defining the period')).toHaveValue('deleted_date');
    expect(screen.getByRole('button', { name: 'Apply goal' })).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Date defining the period'), {
      target: { value: 'paid_at' },
    });
    expect(screen.getByRole('button', { name: 'Apply goal' })).toBeEnabled();
  });

  it('normalizes an externally saved scale and locks visualization; goal edits invalidate calculation cache', () => {
    store().setPeriodGoal(goal);
    const spec = draftSpec(store().draft, 'model');
    spec.display.style = { min: -500, max: 9999 };
    store().init({ kind: 'model', datasetUlid: 'sales', spec });
    expect(store().draft.display.style).toMatchObject({ min: 0, max: 250 });
    store().setDisplayType('bar');
    expect(store().draft.display.type).toBe('gauge');
    store().setPeriodGoal({ ...goal, target: 500 });
    expect(querySpecHash(draftSpec(store().draft, 'model'))).not.toBe(querySpecHash(spec));
    store().setPeriodGoal({ ...goal, from: '2026-08-02' });
    expect(querySpecHash(draftSpec(store().draft, 'model'))).not.toBe(querySpecHash(spec));
  });
});
