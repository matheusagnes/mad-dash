import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactElement } from 'react';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { CalculatedFieldModal } from '../components/CalculatedFieldModal';
import { NamedMetricModal } from '../components/NamedMetricModal';
import { SegmentsSection } from '../components/SegmentsSection';
import { useModelStore } from '../model-store';
import type { AggregatedMetric, CalculatedField, Segment } from '../types';
import { makeDataset, makeDefinition } from './fixtures';

const filter = [{ field: 'country', op: '=' as const, value: 'BR' }];
const metric: AggregatedMetric = {
  name: 'revenue',
  label: 'Receita',
  agg: 'sum',
  field: 'total',
  filter,
};
const field: CalculatedField = {
  name: 'double',
  label: 'Dobro',
  type: 'number',
  expression: 'total * 2',
};
const segment: Segment = { name: 'brazil', label: 'Brasil', filter };

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  const definition = makeDefinition({ metrics: [metric], segments: [segment] });
  definition.fields.push(field);
  useModelStore.getState().init({ dataset: makeDataset({ definition }) });
});

const show = (element: ReactElement) =>
  render(<QueryClientProvider client={new QueryClient()}>{element}</QueryClientProvider>);

/** The conditions have buttons of their own, and none of them is what Enter means. */
it('saves a metric with Enter, with its conditions as they were', async () => {
  const close = vi.fn();
  show(<NamedMetricModal open onOpenChange={close} initial={metric} />);
  await userEvent.type(screen.getByLabelText('Rótulo'), ' total{Enter}');
  expect(close).toHaveBeenCalledWith(false);
  expect(useModelStore.getState().definition.metrics).toEqual([
    { ...metric, label: 'Receita total' },
  ]);
});

it('saves a calculated field with Enter', async () => {
  const close = vi.fn();
  show(<CalculatedFieldModal open onOpenChange={close} initial={field} serverIssue={null} />);
  await userEvent.type(screen.getByLabelText('Rótulo'), ' do total{Enter}');
  expect(close).toHaveBeenCalledWith(false);
  expect(useModelStore.getState().definition.fields.at(-1)).toEqual({
    ...field,
    label: 'Dobro do total',
  });
});

it('saves a segment with Enter', async () => {
  show(<SegmentsSection />);
  await userEvent.click(screen.getByRole('button', { name: /Editar.*Brasil|Editar.*brazil/ }));
  await userEvent.type(screen.getByLabelText('Rótulo'), ' todo{Enter}');
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(useModelStore.getState().definition.segments).toEqual([
    { ...segment, label: 'Brasil todo' },
  ]);
});
