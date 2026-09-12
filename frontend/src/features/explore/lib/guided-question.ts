import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { isTemporal } from '@/features/widgets/lib/model-fields';
import type { ExploreStepInput, ExploreViz } from '../types';

export type GuidedIntent = 'total' | 'trend' | 'ranking';
export interface GuidedSelection {
  intent: GuidedIntent;
  metric: string;
  field: string;
  bucket: 'day' | 'week' | 'month' | 'year';
}

/** Validate actual catalog refs; field names are never treated as business meaning. */
export function guidedPlan(
  selection: GuidedSelection,
  catalog: CatalogItem[],
): { steps: ExploreStepInput[]; viz: ExploreViz } | null {
  if (!catalog.some((item) => item.kind === 'metric' && item.name === selection.metric))
    return null;
  const metric: ExploreStepInput = { kind: 'aggregate', metric: selection.metric };
  if (selection.intent === 'total') return { steps: [metric], viz: 'kpis' };
  const field = catalog.find((item) => item.kind === 'field' && item.name === selection.field);
  if (!field || (selection.intent === 'trend' && !isTemporal(field.type))) return null;
  if (selection.intent === 'trend')
    return {
      steps: [
        { kind: 'group', field: field.name, bucket: selection.bucket },
        metric,
        { kind: 'sort', ref: field.name, dir: 'asc' },
      ],
      viz: 'line',
    };
  return {
    steps: [
      { kind: 'group', field: field.name },
      metric,
      { kind: 'sort', ref: selection.metric, dir: 'desc' },
      { kind: 'sort', ref: field.name, dir: 'asc' },
      { kind: 'limit', n: 10 },
    ],
    viz: 'bar',
  };
}
