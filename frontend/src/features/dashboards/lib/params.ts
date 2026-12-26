// Pure filter/param resolution helpers, ported near-verbatim from the
// reference dashboards store and adapted to the mad-dash backend contract:
// filter defs use {key,label,type,options:[{value,label}],default} (see
// backend-go/engine/dashboard) and explicit bindings live on the LAYOUT item as
// {filterKey: {target: 'field'|'param'|'ignore', field?, op?, param?}}
// instead of on the filter def.
import type { DashboardFilterDef, LayoutItem, WidgetParamDef } from '../types';

/** Session value shape for filters (key → applied value). */
export type FilterValues = Record<string, string>;

/** Normalizes a def's default (scalar or list) into the session string form. */
export function defaultValueOf(def: DashboardFilterDef): string {
  const raw = def.default;
  if (raw === undefined) return '';
  if (Array.isArray(raw)) return raw.map(String).join(def.type === 'date_range' ? '..' : ',');
  return String(raw);
}

/**
 * EFFECTIVE dashboard filter defs: the persisted defs (owner defined them in
 * the filters manager), or — fallback — pseudo-defs from the union of the
 * params declared by the layout's widgets (key = param name, no bindings,
 * dedup by name in layout order).
 *
 * M1 simplification: no endpoint exposes widget param metadata yet, so
 * `widgetParams` is always {} and the bar only shows persisted defs. The
 * auto-union branch stays (and is tested) so it lights up as soon as the
 * widget param metadata endpoint lands.
 */
export function effectiveFilterDefs(
  filters: DashboardFilterDef[] | undefined,
  layout: LayoutItem[],
  widgetParams: Record<string, WidgetParamDef[]>,
): { defs: DashboardFilterDef[]; persisted: boolean } {
  if (filters?.length) return { defs: filters, persisted: true };

  const defs: DashboardFilterDef[] = [];
  const seen = new Set<string>();
  for (const item of layout) {
    for (const p of widgetParams[item.widget] ?? []) {
      if (seen.has(p.name)) continue;
      seen.add(p.name);
      defs.push({
        key: p.name,
        label: p.label ?? p.name,
        type: p.kind === 'select' ? 'select' : 'text',
        options: (p.options ?? []).map((o) => ({ value: o, label: o })),
        ...(p.default !== undefined ? { default: p.default } : {}),
      });
    }
  }
  return { defs, persisted: false };
}

/**
 * Param values to send when rendering ONE widget: for each filter def, the
 * session value (?? default) under the param name of the item's explicit
 * binding or, without a binding, the def's own key (auto-bind — the server
 * ignores undeclared names, so always sending is safe and independent of any
 * widget param metadata cache). Bindings with target 'ignore' skip the
 * widget; 'field' bindings are compiled server-side from the `dash` context
 * through dashboardFiltersForWidget, separately from SQL params.
 */
export function paramsForWidget(
  defs: DashboardFilterDef[],
  filterValues: FilterValues,
  item: LayoutItem,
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
 * Does this filter reach this widget? Explicit binding on the layout item
 * decides first ('ignore' → no); without one, a homonymous param declared by
 * the widget matches (auto-bind). With no metadata (M1) this is `false` —
 * refetch pruning happens through the query key instead: WidgetCell keys its
 * render query on the resolved paramsForWidget(...), so a filter change only
 * refetches widgets whose resolved params actually changed.
 */
export function filterTargetsWidget(
  def: DashboardFilterDef,
  item: LayoutItem,
  widgetParams: WidgetParamDef[],
): boolean {
  const binding = item.bindings?.[def.key];
  if (binding) return binding.target !== 'ignore';
  return widgetParams.some((p) => p.name === def.key);
}

/**
 * Filters that are ACTIVELY narrowing this widget right now.
 *
 * "Actively" excludes the document's own defaults: a filter the AUTHOR baked
 * into the dashboard is part of what the card means, while a value the reader
 * chose (or a drill-down click set) is something they can undo. That is
 * exactly the distinction a zero-row card has to make — "this query has no
 * rows" and "your filters removed them all" need different answers, and the
 * second one needs a way out.
 *
 * A 'field' binding counts: it is compiled server-side and narrows the query
 * just as much as a param. Only 'ignore' leaves the widget untouched.
 */
export function activeFilterKeysForWidget(
  defs: DashboardFilterDef[],
  filterValues: FilterValues,
  item: LayoutItem,
): string[] {
  const keys: string[] = [];
  for (const def of defs) {
    if (item.bindings?.[def.key]?.target === 'ignore') continue;
    const value = filterValues[def.key] ?? '';
    if (value === '' || value === defaultValueOf(def)) continue;
    keys.push(def.key);
  }
  return keys;
}

/**
 * Deterministic key for a params object (sorted keys) — the widget render
 * query key segment. Two equal param sets always hash identically, so filter
 * changes that do not reach a widget do not change its query key.
 */
export function stableParamsKey(params: Record<string, string>): string {
  const keys = Object.keys(params).sort();
  if (keys.length === 0) return '';
  return JSON.stringify(Object.fromEntries(keys.map((k) => [k, params[k]])));
}

/** Dashboard names travel separately; the server resolves fields and SQL parameters. */
export function dashboardFiltersForWidget(
  defs: DashboardFilterDef[],
  filterValues: FilterValues,
  item: LayoutItem,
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
