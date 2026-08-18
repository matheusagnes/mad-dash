/**
 * Well compatibility. Two rule sets, same WellAccept contract:
 *
 * - SQL kind (result columns): numeric columns → metric well; anything →
 *   dimension well.
 * - Model kind (catalog items): named metrics ONLY in the metric well;
 *   the metric well takes named metrics OR numeric fields (default agg);
 *   the dimension well takes any FIELD (never a named metric).
 *
 * Reasons are i18n keys (builder namespace) rendered next to the dimmed well.
 */
import type { CatalogItem } from './model-fields';
import { PIVOT_ZONE_CAPS, type PivotDraft, type PivotZoneId } from './pivot-spec';
import type { ResultColumn } from '../types';

export type WellId = 'dimension' | 'metric';

export type WellAccept = { ok: true } | { ok: false; reasonKey: string };

export function wellAccepts(well: WellId, column: ResultColumn): WellAccept {
  if (well === 'metric') {
    return column.type === 'number'
      ? { ok: true }
      : { ok: false, reasonKey: 'builder:wells.reasons.metricNumeric' };
  }
  return { ok: true };
}

/** Default landing well for a column (click-to-add path). */
export function defaultWell(column: ResultColumn): WellId {
  return column.type === 'number' ? 'metric' : 'dimension';
}

/** Model kind: which well may a catalog item (field / named metric) land in. */
export function modelWellAccepts(well: WellId, item: CatalogItem): WellAccept {
  if (item.kind === 'metric') {
    return well === 'metric'
      ? { ok: true }
      : { ok: false, reasonKey: 'builder:wells.reasons.metricNotDimension' };
  }
  if (well === 'metric') {
    return item.type === 'number'
      ? { ok: true }
      : { ok: false, reasonKey: 'builder:wells.reasons.metricNumeric' };
  }
  return { ok: true };
}

/** First accepting well for a catalog item (click-to-add / Enter path). */
export function modelDefaultWell(item: CatalogItem): WellId {
  if (item.kind === 'metric') return 'metric';
  return item.type === 'number' ? 'metric' : 'dimension';
}

// ---- pivot kind (zone accept rules) ----
//
// rows/cols take FIELDS only (a field may appear on one axis at a time);
// values take named metrics OR numeric raw fields (same sum-default rule as
// the model metric well). Caps are server-enforced; a full zone rejects the
// drop client-side so it dims 40% with the reason.

export type { PivotZoneId } from './pivot-spec';

/** The slice of the pivot draft the accept rules read (zones only). */
export type PivotZonesState = Pick<PivotDraft, 'rows' | 'cols' | 'values'>;

/** May a catalog item (field / named metric) land in this pivot zone? */
export function pivotZoneAccepts(
  zone: PivotZoneId,
  item: CatalogItem,
  pivot: PivotZonesState,
): WellAccept {
  if (zone === 'values') {
    if (item.kind !== 'metric' && item.type !== 'number') {
      return { ok: false, reasonKey: 'builder:pivot.reasons.valuesNumeric' };
    }
    if (pivot.values.some((v) => v.metric === item.name)) {
      return { ok: false, reasonKey: 'builder:pivot.reasons.duplicate' };
    }
    if (pivot.values.length >= PIVOT_ZONE_CAPS.values) {
      return { ok: false, reasonKey: 'builder:pivot.reasons.valuesFull' };
    }
    return { ok: true };
  }
  if (item.kind === 'metric') {
    return { ok: false, reasonKey: 'builder:pivot.reasons.fieldsOnly' };
  }
  if ([...pivot.rows, ...pivot.cols].some((e) => e.field === item.name)) {
    return { ok: false, reasonKey: 'builder:pivot.reasons.duplicate' };
  }
  if (pivot[zone].length >= PIVOT_ZONE_CAPS[zone]) {
    return {
      ok: false,
      reasonKey: zone === 'rows' ? 'builder:pivot.reasons.rowsFull' : 'builder:pivot.reasons.colsFull',
    };
  }
  return { ok: true };
}

/** First accepting zone for a catalog item (click-to-add / Enter path):
 *  metrics and numeric fields → values, other fields → rows, then cols. */
export function pivotDefaultZone(item: CatalogItem, pivot: PivotZonesState): PivotZoneId {
  const order: PivotZoneId[] =
    item.kind === 'metric' || item.type === 'number'
      ? ['values', 'rows', 'cols']
      : ['rows', 'cols'];
  return order.find((zone) => pivotZoneAccepts(zone, item, pivot).ok) ?? order[0];
}
