// Pure filter/param resolution helpers for the embed entry.
//
// DELIBERATE DUPLICATION of the three pure helpers in
// src/features/dashboards/lib/params.ts: the embed bundle must never import
// from @/features (bundle isolation — the iframe cannot pull the studio
// module graph; enforced by scripts/check-shared-css.mjs), so the logic is
// copied here against the embed's own types and covered by its own tests
// (lib/params.test.ts). Keep the semantics in sync with the studio copy.
import type { EmbedFilterDef, EmbedLayoutItem } from '../types';

/** Session value shape for filters (key → applied value). */
export type FilterValues = Record<string, string>;

/** Normalizes a def's default (scalar or list) into the session string form. */
export function defaultValueOf(def: EmbedFilterDef): string {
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
 * the snapshot context using dashboardFiltersForWidget's separate values. Locked filters
 * are pinned by the token server-side, but their values still resolve here so
 * the cell's params key reflects what the server will effectively apply.
 */
export function paramsForWidget(
  defs: EmbedFilterDef[],
  filterValues: FilterValues,
  item: EmbedLayoutItem,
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
  defs: EmbedFilterDef[],
  filterValues: FilterValues,
  item: EmbedLayoutItem,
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
