import type { ModelFilterSpec, ModelWidgetSpec } from '@/features/widgets/types';
import type { Block, LineBlock } from '@/shared/blocks/types';
import { rangeOf } from '@/shared/period/period';
import type { Metric } from '../api';

export const GRAINS = ['day', 'week', 'month', 'quarter', 'year'] as const;
export type Grain = (typeof GRAINS)[number];

/** By a period of the date of each metric, by a field, or with nothing for one number. */
export type View = { grain: Grain } | { field: string } | null;

const MOST_GROUPS = 12;
const MOST_POINTS = 100;

/** The question about one metric. Null when its model has not what the view needs. */
export function questionOf(
  metric: Metric,
  view: View,
  period: string,
  today: string,
): ModelWidgetSpec | null {
  const days = period === '' ? null : rangeOf(period, today);
  const date = metric.dateField;
  if (date === null && (days !== null || (view !== null && 'grain' in view))) return null;
  if (
    view !== null &&
    'field' in view &&
    !metric.dimensions.some(({ name }) => name === view.field)
  )
    return null;

  const filters: ModelFilterSpec[] =
    days === null || date === null
      ? []
      : [{ field: date, op: 'between', value: [days[0], days[1]] }];
  const base = { metrics: [metric.name], filters };
  if (view === null)
    return {
      query: { ...base, dimensions: [], orderBy: [], limit: 1 },
      display: { type: 'kpis', style: {} },
    };
  if ('grain' in view)
    // The last ones, when there are more than fit. `joined` puts them in order.
    return {
      query: {
        ...base,
        dimensions: [{ field: date as string, bucket: view.grain }],
        orderBy: [{ ref: date as string, dir: 'desc' }],
        limit: MOST_POINTS,
      },
      display: { type: 'line', style: {} },
    };
  return {
    query: {
      ...base,
      dimensions: [{ field: view.field }],
      orderBy: [
        { ref: metric.name, dir: 'desc' },
        { ref: view.field, dir: 'asc' },
      ],
      limit: MOST_GROUPS,
    },
    display: { type: 'bar', style: {} },
  };
}

/** The fields that every metric can be seen by. They are the same when they have the same name. */
export const sharedDimensions = (metrics: Metric[]) =>
  (metrics[0]?.dimensions ?? []).filter((field) =>
    metrics.every((metric) => metric.dimensions.some(({ name }) => name === field.name)),
  );

/** Whether one axis can say the numbers of all of them. */
export const isSameKind = (metrics: Metric[]) =>
  new Set(metrics.map(({ semanticType }) => semanticType ?? '')).size <= 1;

/** One chart of the lines of several, or null when something is not a line. */
export function joined(blocks: Block[], names: string[]): LineBlock | null {
  const lines = blocks.filter((block): block is LineBlock => block.type === 'line');
  if (lines.length === 0 || lines.length !== blocks.length) return null;
  const xLabels = [...new Set(lines.flatMap((line) => line.xLabels))].sort();
  const series = lines.flatMap((line, index) =>
    line.series.map((one) => {
      const missing: number[] = [];
      const points = xLabels.map((label, at) => {
        const from = line.xLabels.indexOf(label);
        if (from < 0 || one.missing?.includes(from)) missing.push(at);
        return from < 0 ? 0 : one.points[from];
      });
      return { ...one, name: names[index], color: `var(--c-${(index % 8) + 1})`, points, missing };
    }),
  );
  // The keys of a click are of each question.
  return { type: 'line', xLabels, series, labelFormat: lines[0].labelFormat };
}
