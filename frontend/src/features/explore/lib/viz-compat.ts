/**
 * Which visualizations the current question can wear.
 *
 * The arity rules are NOT re-invented here: `table`, `bar`, `line` and `kpis`
 * go through the widget builder's viz registry, which already mirrors the
 * server's display matrix (engine/block and engine/widget). Only `pivot`
 * needs a rule of its own — it is a different widget kind, so the registry
 * has no entry for it.
 *
 * Switching viz is free by design: the question is untouched, so an
 * incompatible choice is DISABLED with a reason instead of silently
 * producing a broken block.
 */
import { vizMeta } from '@/features/widgets/viz-registry';
import type { ResultColumn, WellMapping } from '@/features/widgets/types';
import { questionCalculations } from './question-spec';
import { isAggregateStep, isGroupStep, type ExploreQuestion, type ExploreViz } from '../types';

export type VizAccept = { ok: true } | { ok: false; reasonKey: string };

/**
 * The two-well view of a question the registry understands: the FIRST
 * grouping plays the label column, the aggregates play the value columns.
 */
export function questionMapping(question: ExploreQuestion): WellMapping {
  const groups = question.steps.filter(isGroupStep).map((step) => step.field);
  return {
    labelCol: groups[0] ?? null,
    groupCols: groups.slice(1),
    valueCols: question.steps.filter(isAggregateStep).map((step) => step.metric),
    calculations: questionCalculations(question.steps).map((calculation) => calculation.name),
  };
}

/**
 * @param columns the source catalog as result columns — lets the registry's
 *                temporal checks see field types (empty stays permissive).
 */
export function vizAccepts(
  viz: ExploreViz,
  question: ExploreQuestion,
  columns: ResultColumn[] = [],
): VizAccept {
  if (viz === 'pivot') {
    const groups = question.steps.filter(isGroupStep).length;
    const metrics = question.steps.filter(isAggregateStep).length;
    if (groups === 0) return { ok: false, reasonKey: 'explore:viz.reasons.pivotNeedsGroup' };
    if (metrics === 0) return { ok: false, reasonKey: 'explore:viz.reasons.pivotNeedsMetric' };
    return { ok: true };
  }
  return vizMeta(viz).accepts(questionMapping(question), columns);
}

/** Every viz with its verdict, in switcher order. */
export function vizOptions(
  vizzes: readonly ExploreViz[],
  question: ExploreQuestion,
  columns: ResultColumn[] = [],
): Array<{ viz: ExploreViz; accept: VizAccept }> {
  return vizzes.map((viz) => ({ viz, accept: vizAccepts(viz, question, columns) }));
}

/**
 * The viz to fall back to when the current one stops accepting the question
 * (a step edit can strand it). `table` takes anything, so this always
 * resolves.
 */
export function fallbackViz(question: ExploreQuestion, columns: ResultColumn[] = []): ExploreViz {
  return vizAccepts(question.viz, question, columns).ok ? question.viz : 'table';
}
