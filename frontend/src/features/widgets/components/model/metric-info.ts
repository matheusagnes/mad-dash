/**
 * Resolves what a metric-well ref IS against the dataset definition: a named
 * metric (label + agg + source field) or a raw numeric field (server default
 * agg = sum). Shared by MetricRow, MetricPopover and the summary bar.
 */
import { isCalculatedMetric, type Dataset, type MetricAgg } from '@/features/datasets/types';

export interface MetricInfo {
  ref: string;
  label: string;
  named: boolean;
  /** 'calculated' for a metric made of others, whose expression is in fieldLabel. */
  agg: MetricAgg | 'calculated';
  /** Label of the aggregated field ('*' counts rows). */
  fieldLabel: string;
  hasFilter: boolean;
  /** True when the ref no longer exists in the dataset definition. */
  missing: boolean;
}

export function metricInfo(ref: string, dataset: Dataset | null): MetricInfo {
  const named = dataset?.definition.metrics.find((m) => m.name === ref) ?? null;
  if (named && isCalculatedMetric(named)) {
    return {
      ref,
      label: named.label,
      named: true,
      agg: 'calculated',
      fieldLabel: named.expression,
      hasFilter: false,
      missing: false,
    };
  }
  if (named) {
    const field =
      named.field === '*'
        ? '*'
        : (dataset?.definition.fields.find((f) => f.name === named.field)?.label ?? named.field);
    return {
      ref,
      label: named.label,
      named: true,
      agg: named.agg,
      fieldLabel: field,
      hasFilter: Array.isArray(named.filter) && named.filter.length > 0,
      missing: false,
    };
  }
  const field = dataset?.definition.fields.find((f) => f.name === ref) ?? null;
  return {
    ref,
    label: field?.label ?? ref,
    named: false,
    agg: 'sum',
    fieldLabel: field?.label ?? ref,
    hasFilter: false,
    missing: dataset !== null && field === null,
  };
}
