/**
 * Pure edits over the segments and the metrics of a model. A metric may be made of
 * segments, and calculated with other metrics.
 */
import {
  isCalculatedMetric,
  type MetricCondition,
  type MetricFilter,
  type NamedMetric,
  type Segment,
} from '../types';

export interface Meaning {
  segments: Segment[];
  metrics: NamedMetric[];
}

// A name followed by "(" is a function, even when a metric is also called "total".
const NAME = /[A-Za-z_][A-Za-z0-9_]*(?!\w|\s*\()/g;

export function metricReads(metric: NamedMetric, name: string): boolean {
  return (
    isCalculatedMetric(metric) && (metric.expression.match(NAME) ?? ([] as string[])).includes(name)
  );
}

/** Adds a metric, or puts it where `replaced` was. A new name follows into the other metrics. */
export function putMetric(
  metrics: readonly NamedMetric[],
  replaced: string | null,
  next: NamedMetric,
): NamedMetric[] {
  if (replaced === null) return [...metrics, next];
  return metrics.map((metric) => {
    if (metric.name === replaced) return next;
    if (!isCalculatedMetric(metric)) return metric;
    const rename = (name: string) => (name === replaced ? next.name : name);
    return { ...metric, expression: metric.expression.replace(NAME, rename) };
  });
}

/** Leaves out what `lost` tells, and then every metric that was calculated with it. */
export function dropMetrics(
  metrics: readonly NamedMetric[],
  lost: (metric: NamedMetric) => boolean,
): NamedMetric[] {
  let kept = metrics.filter((metric) => !lost(metric));
  let gone = metrics.filter(lost);
  while (gone.length > 0) {
    const names = gone.map((metric) => metric.name);
    gone = kept.filter((metric) => names.some((name) => metricReads(metric, name)));
    kept = kept.filter((metric) => !gone.includes(metric));
  }
  return kept;
}

const conditionsOf = (metric: NamedMetric): MetricCondition[] =>
  isCalculatedMetric(metric) ? [] : (metric.filter ?? []);

const reads = (row: MetricCondition, name: string) => 'field' in row && row.field === name;

export function metricUsesField(metric: NamedMetric, name: string): boolean {
  return (
    !isCalculatedMetric(metric) &&
    (metric.field === name || conditionsOf(metric).some((row) => reads(row, name)))
  );
}

/** Changes the conditions of every metric that has some. */
function mapConditions(
  metrics: readonly NamedMetric[],
  change: (row: MetricCondition) => MetricCondition,
): NamedMetric[] {
  return metrics.map((metric) =>
    isCalculatedMetric(metric) || !metric.filter
      ? metric
      : { ...metric, filter: metric.filter.map(change) },
  );
}

/** The new name of a field follows into what reads it. */
export function renameField({ segments, metrics }: Meaning, name: string, next: string): Meaning {
  if (name === next) return { segments, metrics };
  const renamed = <T extends MetricCondition>(row: T): T =>
    reads(row, name) ? { ...row, field: next } : row;
  return {
    segments: segments.map((segment) => ({
      ...segment,
      filter: segment.filter.map((row: MetricFilter) => renamed(row)),
    })),
    metrics: mapConditions(metrics, renamed).map((metric) =>
      !isCalculatedMetric(metric) && metric.field === name ? { ...metric, field: next } : metric,
    ),
  };
}

/** Adds a segment, or puts it where `replaced` was. A new name follows into the metrics. */
export function putSegment(
  { segments, metrics }: Meaning,
  replaced: string | null,
  next: Segment,
): Meaning {
  if (replaced === null) return { segments: [...segments, next], metrics };
  return {
    segments: segments.map((segment) => (segment.name === replaced ? next : segment)),
    metrics: mapConditions(metrics, (row) =>
      'segment' in row && row.segment === replaced ? { segment: next.name } : row,
    ),
  };
}

/** Leaves out the segments that `lost` tells, and the metrics made of them. */
export function dropSegments(
  { segments, metrics }: Meaning,
  lost: (segment: Segment) => boolean,
): Meaning {
  const gone = segments.filter(lost).map((segment) => segment.name);
  return {
    segments: segments.filter((segment) => !gone.includes(segment.name)),
    metrics: dropMetrics(metrics, (metric) =>
      conditionsOf(metric).some((row) => 'segment' in row && gone.includes(row.segment)),
    ),
  };
}

/** Leaves out the segments and the metrics that read one of the fields. */
export function dropFields(meaning: Meaning, names: readonly string[]): Meaning {
  const kept = dropSegments(meaning, (segment) =>
    segment.filter.some((row) => names.includes(row.field)),
  );
  return {
    ...kept,
    metrics: dropMetrics(kept.metrics, (metric) =>
      names.some((name) => metricUsesField(metric, name)),
    ),
  };
}
