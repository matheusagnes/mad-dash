/**
 * suggestViz() — field-signature → suggested block type (plan §suggestViz).
 * Runs only while typeLocked=false; it proposes, never overrides a manual
 * choice. Signature = (dimension present? and its type, metric count).
 *
 *   no dim, ≥1 metric          → kpis   (single-row scorecards)
 *   date/datetime dim, ≥1 m    → line   (time series)
 *   dim, exactly 1 metric      → bar    (categorical ranking)
 *   dim, ≥2 metrics            → bars   (grouped comparison)
 *   dim, 0 metrics             → table  (nothing to aggregate visually)
 *   nothing mapped             → null   (no basis to suggest)
 *
 * `stages` is deliberately NEVER suggested: it is an authoring intent — the
 * ordering of the rows and the meaning of each gap only exist in a
 * hand-designed sequence, and nothing in a field signature implies one.
 * Suggesting it would hijack the common "dim + 1 metric → bar" case.
 */
import type { BlockType, ResultColumn, WellMapping } from '../types';

export function suggestViz(mapping: WellMapping, columns: ResultColumn[]): BlockType | null {
  const dim = mapping.labelCol ? (columns.find((c) => c.name === mapping.labelCol) ?? null) : null;
  const metricCount = mapping.valueCols.length + (mapping.calculations?.length ?? 0);

  if (!mapping.labelCol && metricCount === 0) return null;
  if (!mapping.labelCol) return 'kpis';
  if (metricCount === 0) return 'table';
  if (dim && (dim.type === 'date' || dim.type === 'datetime')) return 'line';
  if (metricCount === 1) return 'bar';
  return 'bars';
}
