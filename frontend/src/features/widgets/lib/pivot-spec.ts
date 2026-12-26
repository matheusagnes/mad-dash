/**
 * Pivot-kind draft ⇄ canonical spec (the lib/model-spec counterpart for
 * kind=pivot). The builder store keeps a PivotDraft (zone rows with stable
 * ids, raw filter inputs); this module owns the pure derivation both ways:
 *
 * - pivotDraftSpec():   draft → wire spec {pivot:{rows,cols,values,options,
 *   filters}, params?}. Filters reuse the model kind's mechanism VERBATIM
 *   (compileFilterDrafts / paramsFromFilterDrafts) — same ModelFilterSpec
 *   wire shape, same spec.params declaration for param-backed rows.
 * - hydratePivotDraft(): saved spec → draft (editing a widget).
 *
 * Zone caps (≤3 rows / ≤2 cols / ≤5 values) are ENFORCED SERVER-SIDE; the
 * client only dims a full zone during drag (field-compat.pivotZoneAccepts).
 * There is no row limit for pivot v1 ("limitless" — server caps cells).
 */
import { groupingOf, type Grouping } from './grouping';
import {
  PIVOT_OPTION_DEFAULTS,
  type WidgetDisplay,
  type PivotOptions,
  type PivotWidgetSpec,
  type PivotAxisFieldSpec,
} from '../types';
import type { Calculation } from './calculations';
import { writtenInPivot, type WrittenPivot } from './steps';
import {
  clicksOf,
  compileFilterDrafts,
  hydrateFilterDraft,
  nextId,
  paramsFromFilterDrafts,
  type ModelFilterDraft,
} from './model-spec';

// ---- draft shapes ----

export type PivotZoneId = 'rows' | 'cols' | 'values';
export type PivotAxisId = 'rows' | 'cols';

/** Server caps mirrored client-side ONLY to dim a full zone during drag. */
export const PIVOT_ZONE_CAPS: Record<PivotZoneId, number> = {
  rows: 3,
  cols: 2,
  values: 5,
};

export interface PivotAxisDraft extends Grouping {
  /** Stable row id (drag/sort/popover identity — never on the wire). */
  id: string;
  field: string;
}

export interface PivotValueDraft {
  id: string;
  /** Named-metric name OR numeric field ref (server default agg = sum). */
  metric: string;
}

export interface PivotDraft {
  datasetUlid: string | null;
  rows: PivotAxisDraft[];
  cols: PivotAxisDraft[];
  values: PivotValueDraft[];
  options: PivotOptions;
  filters: ModelFilterDraft[];
  calculations: Calculation[];
  /** What Explore made, which goes back as it came. */
  written?: WrittenPivot;
}

export const emptyPivot = (): PivotDraft => ({
  datasetUlid: null,
  rows: [],
  cols: [],
  values: [],
  options: { ...PIVOT_OPTION_DEFAULTS },
  filters: [],
  calculations: [],
});

/** ≥1 row AND ≥1 value — the pivot preview/save gate. */
export function isPivotRunnable(pivot: PivotDraft): boolean {
  return pivot.rows.length > 0 && pivot.values.length > 0;
}

// ---- draft → spec ----

/** The canonical kind=pivot spec derived from the draft. Options and filters
 *  are always emitted (options in full), so the wire shape is deterministic.
 *  The style and the drill are the ones of the shared draft.display. */
export function pivotDraftSpec(
  pivot: PivotDraft,
  display: Partial<WidgetDisplay> = {},
): PivotWidgetSpec {
  const { style = {} } = display;
  const clicks = clicksOf(display, pivot.written !== undefined);
  const hasStyle = Object.values(style).some((choice) => choice !== undefined);
  const params = paramsFromFilterDrafts(pivot.filters);
  return {
    pivot: {
      rows: pivot.rows.map((r) => ({
        field: r.field,
        ...groupingOf(r),
      })),
      cols: pivot.cols.map((c) => ({
        field: c.field,
        ...groupingOf(c),
      })),
      values: pivot.values.map((v) => ({ metric: v.metric })),
      options: { ...pivot.options },
      filters: compileFilterDrafts(pivot.filters),
      ...(pivot.calculations.length > 0 ? { calculations: pivot.calculations } : {}),
      ...pivot.written,
    },
    ...(params.length > 0 ? { params } : {}),
    ...(hasStyle || Object.keys(clicks).length > 0
      ? { display: { ...(hasStyle ? { style } : {}), ...clicks } }
      : {}),
  };
}

// ---- spec → draft ----

/** Reverse of pivotDraftSpec(): a draft from a saved spec (edit hydration).
 *  Absent options fall back to PIVOT_OPTION_DEFAULTS. */
export function hydratePivotDraft(spec: PivotWidgetSpec, datasetUlid: string | null): PivotDraft {
  const axis = (entries: PivotAxisFieldSpec[]): PivotAxisDraft[] =>
    entries.map((e) => ({
      id: nextId('pvt'),
      field: e.field,
      ...groupingOf(e),
    }));
  // Every list is optional on the wire (hand-written/seeded specs) — never
  // assume presence during hydration.
  const pivot = spec.pivot ?? {};
  const written = writtenInPivot(pivot);

  return {
    datasetUlid,
    rows: axis(pivot.rows ?? []),
    cols: axis(pivot.cols ?? []),
    values: (pivot.values ?? []).map((v) => ({ id: nextId('pvv'), metric: v.metric })),
    options: { ...PIVOT_OPTION_DEFAULTS, ...(pivot.options ?? {}) },
    filters: (pivot.filters ?? []).map(hydrateFilterDraft),
    calculations: pivot.calculations ?? [],
    ...(written ? { written } : {}),
  };
}
