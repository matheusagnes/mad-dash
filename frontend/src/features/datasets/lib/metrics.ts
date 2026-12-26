/** Pure edits over the metrics of a model, which may be calculated with each other. */
import { isCalculatedMetric, type NamedMetric } from '../types';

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

export function metricUsesField(metric: NamedMetric, name: string): boolean {
  return (
    !isCalculatedMetric(metric) &&
    (metric.field === name || (metric.filter ?? []).some((row) => row.field === name))
  );
}
