/**
 * Plain-language summary of the current draft, rendered by SpecSummaryBar.
 * Pure: returns structured parts; the component translates/joins them
 * ("Barras · país por total · limite 100 · 2 parâmetros").
 */
import type { BlockType, WellMapping, WidgetParam } from '../types';

export interface SpecSummary {
  /** i18n key of the viz label (builder:viz.<type>). */
  vizKey: string;
  type: BlockType;
  dimension: string | null;
  metrics: string[];
  limit: number | null;
  paramCount: number;
  /** True once the draft can produce a preview (ran + mapped). */
  ready: boolean;
}

export function specSummary(input: {
  type: BlockType;
  mapping: WellMapping;
  params: WidgetParam[];
  limit: number | null;
  ready: boolean;
}): SpecSummary {
  return {
    vizKey: `builder:viz.${input.type}`,
    type: input.type,
    dimension: input.mapping.labelCol,
    metrics: [...input.mapping.valueCols],
    limit: input.limit,
    paramCount: input.params.length,
    ready: input.ready,
  };
}

// ---- model kind ----

export interface ModelSummaryMetric {
  label: string;
  /** builder:metric.aggs.<agg> — null for numeric-field metrics (default agg). */
  aggKey: string | null;
}

export interface ModelSummaryDimension {
  label: string;
  /** builder:dimension.buckets.<bucket> when the dimension is bucketed. */
  bucketKey: string | null;
}

export interface ModelSummary {
  vizKey: string;
  type: BlockType;
  metrics: ModelSummaryMetric[];
  dimensions: ModelSummaryDimension[];
  limit: number | null;
  /** True when the limit reads as a top-N (an explicit ordering exists). */
  topN: boolean;
  filterCount: number;
  ready: boolean;
}

// ---- pivot kind ----

export interface PivotSummary {
  /** Value labels, in zone order ("revenue"). */
  values: string[];
  /** Row+col axis parts, in nesting order — bucketed ones read
   *  "quarter (trimestre)" (the component resolves the bucket label). */
  axes: ModelSummaryDimension[];
  filterCount: number;
  ready: boolean;
}

/** Pivot one-liner parts ("revenue por country × quarter (trimestre)"). */
export function pivotSummary(input: {
  values: string[];
  axes: ModelSummaryDimension[];
  filterCount: number;
  ready: boolean;
}): PivotSummary {
  return {
    values: [...input.values],
    axes: [...input.axes],
    filterCount: input.filterCount,
    ready: input.ready,
  };
}

/** Model-kind one-liner parts ("Soma de Revenue por Country · top 12"). */
export function modelSummary(input: {
  type: BlockType;
  metrics: ModelSummaryMetric[];
  dimensions: ModelSummaryDimension[];
  limit: number | null;
  ordered: boolean;
  filterCount: number;
  ready: boolean;
}): ModelSummary {
  return {
    vizKey: `builder:viz.${input.type}`,
    type: input.type,
    metrics: input.metrics,
    dimensions: input.dimensions,
    limit: input.limit,
    topN: input.limit !== null && input.limit > 0 && input.ordered,
    filterCount: input.filterCount,
    ready: input.ready,
  };
}
