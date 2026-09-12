// Pure filter/param resolution helpers for the public-page entry.
//
// DELIBERATE DUPLICATION of the three pure helpers in
// src/features/dashboards/lib/params.ts: a standalone entry must never import
// from @/features (bundle isolation — the public page cannot pull the studio
// module graph; enforced by scripts/check-shared-css.mjs), so the logic is
// copied here against this entry's own types and covered by its own tests
// (lib/params.test.ts). Keep the semantics in sync with the studio copy.
import type { PublicFilterDef, PublicLayoutItem } from '../types';

/** Session value shape for filters (key → applied value). */
export type FilterValues = Record<string, string>;

/** Normalizes a def's default (scalar or list) into the session string form. */
export function defaultValueOf(def: PublicFilterDef): string {
  const raw = def.default;
  if (raw === undefined) return '';
  if (Array.isArray(raw)) return raw.map(String).join(def.type === 'date_range' ? '..' : ',');
  return String(raw);
}

/**
 * Param values to send when rendering ONE widget: for each filter def, the
 * session value (?? default) under the param name of the item's explicit
 * binding or, without a binding, the def's own key (auto-bind — the server
 * ignores undeclared names, so always sending is safe). Bindings with target
 * 'ignore' skip the widget; 'field' bindings are compiled server-side from
 * the snapshot context using dashboardFiltersForWidget's separate values. The public
 * channel additionally PRUNES anything that is not one of the dashboard's own
 * published filter keys, so a hand-crafted URL cannot widen the query.
 */
export function paramsForWidget(
  defs: PublicFilterDef[],
  filterValues: FilterValues,
  item: PublicLayoutItem,
): Record<string, string> {
  const out: Record<string, string> = {};
  for (const def of defs) {
    const binding = item.bindings?.[def.key];
    if (binding && binding.target !== 'param') continue; // 'field' | 'ignore'
    const value = filterValues[def.key] ?? defaultValueOf(def);
    if (value === '') continue; // unset filter — nothing to send
    out[binding?.param ?? def.key] = value;
  }
  return out;
}

/**
 * Deterministic key for a params object (sorted keys) — the cell's render
 * identity. Two equal param sets always hash identically, so a filter change
 * that does not reach a widget does not change its key (and the store skips
 * the re-render).
 */
export function stableParamsKey(params: Record<string, string>): string {
  const keys = Object.keys(params).sort();
  if (keys.length === 0) return '';
  return JSON.stringify(Object.fromEntries(keys.map((k) => [k, params[k]])));
}

/** Dashboard names travel separately; the server resolves fields and SQL parameters. */
export function dashboardFiltersForWidget(
  defs: PublicFilterDef[],
  filterValues: FilterValues,
  item: PublicLayoutItem,
): Record<string, string> {
  const out: Record<string, string> = {};
  for (const def of defs) {
    if (item.bindings?.[def.key]?.target === 'ignore') continue;
    if (!Object.hasOwn(filterValues, def.key) && def.default === undefined) continue;
    // Explicit empty values are retained so clearing a default is meaningful.
    out[def.key] = filterValues[def.key] ?? defaultValueOf(def);
  }
  return out;
}

/** Include field selections in request identity without changing param-only keys. */
export function renderParamsKey(
  params: Record<string, string>,
  filters: Record<string, string>,
): string {
  return Object.keys(filters).length === 0
    ? stableParamsKey(params)
    : JSON.stringify([stableParamsKey(params), stableParamsKey(filters)]);
}
