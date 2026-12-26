// Pure structural diff between two dashboard documents ({layout, filters}) —
// the published snapshot vs the current draft. Powers the PublishBar dirty
// count, the PublishModal change list and the versions compare pane.
//
// Change vocabulary (fixed contract, mirrored by i18n dash.changes.*):
//   widget_added | widget_removed | widget_moved | widget_resized | widget_changed
//   text_added   | text_removed   | text_changed
//   tab_added    | tab_removed    | tab_renamed
//   filter_added | filter_removed | filter_changed | scenarios_changed
// A binding change on a layout item surfaces as filter_changed for that
// filter key, carrying the widget it binds (the geometry didn't move — what
// changed is how the filter reaches the widget). Moving a widget to another
// TAB is a widget_moved: the cell went somewhere else, which is exactly what
// that word means to the person reading the list.
//
// Either side may still be a LEGACY (tab-less) layout — the published side
// usually is, right after the feature ships — so both go through normalizeDoc
// before anything is compared.
import { isTextItem, normalizeDoc, sourcesOf } from './layout';
import type { DashboardFilterDef, LayoutBinding, LayoutSource, TextItem } from '../types';

export interface DashboardDoc {
  layout: LayoutSource;
  filters: DashboardFilterDef[];
}

export const EMPTY_DOC: DashboardDoc = { layout: [], filters: [] };

/**
 * Whether a change list is an ANSWER. The published side of the diff is a
 * REQUEST, so an empty list means "no changes" only once it resolved:
 * 'pending' while the snapshot loads, 'unavailable' when it failed. Rendering
 * "nothing changed" in either state would deny unpublished work exists.
 */
export type ChangesState = 'ready' | 'pending' | 'unavailable';

export type DashboardChange =
  | { type: 'widget_added'; widget: string }
  | { type: 'widget_removed'; widget: string }
  | {
      type: 'widget_moved';
      widget: string;
      from: { x: number; y: number };
      to: { x: number; y: number };
    }
  | {
      type: 'widget_resized';
      widget: string;
      from: { w: number; h: number };
      to: { w: number; h: number };
    }
  | { type: 'widget_changed'; widget: string }
  | { type: 'text_added'; id: string; title: string }
  | { type: 'text_removed'; id: string; title: string }
  | { type: 'text_changed'; id: string; title: string }
  | { type: 'tab_added'; id: string; title: string }
  | { type: 'tab_removed'; id: string; title: string }
  | { type: 'tab_renamed'; id: string; title: string; from: string }
  | { type: 'filter_added'; key: string }
  | { type: 'filter_removed'; key: string }
  | { type: 'filter_changed'; key: string; widget?: string }
  | { type: 'scenarios_changed' };

/** First non-empty markdown line, unmarked and shortened — the card's name. */
export function textTitle(item: TextItem): string {
  const line = (['sheet', 'live'].includes(item.variant) ? (item.title ?? '') : item.text)
    .split('\n')
    .map((l) => l.replace(/^\s*(#{1,6}|[-*>]|\d+[.)])\s*/, '').trim())
    .find((l) => l !== '');
  if (line === undefined || line === '') return '';
  return line.length > 40 ? `${line.slice(0, 40)}…` : line;
}

/** Key-order-independent deep equality (documents are plain JSON). */
function canonical(value: unknown): string {
  if (value === null || typeof value !== 'object') return JSON.stringify(value) ?? 'undefined';
  if (Array.isArray(value)) return `[${value.map(canonical).join(',')}]`;
  const entries = Object.entries(value as Record<string, unknown>)
    .filter(([, v]) => v !== undefined)
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0));
  return `{${entries.map(([k, v]) => `${JSON.stringify(k)}:${canonical(v)}`).join(',')}}`;
}

function sameBinding(a: LayoutBinding | undefined, b: LayoutBinding | undefined): boolean {
  if (a === undefined || b === undefined) return a === b;
  return canonical(a) === canonical(b);
}

export function diffDashboard(published: DashboardDoc, draft: DashboardDoc): DashboardChange[] {
  const changes: DashboardChange[] = [];

  const publishedDoc = normalizeDoc(published.layout);
  const draftDoc = normalizeDoc(draft.layout);

  // ---- tabs ----
  const tabsBefore = new Map(publishedDoc.tabs.map((tab) => [tab.id, tab]));
  const tabsAfter = new Map(draftDoc.tabs.map((tab) => [tab.id, tab]));

  for (const tab of draftDoc.tabs) {
    if (!tabsBefore.has(tab.id)) changes.push({ type: 'tab_added', id: tab.id, title: tab.title });
  }
  for (const tab of publishedDoc.tabs) {
    if (!tabsAfter.has(tab.id)) changes.push({ type: 'tab_removed', id: tab.id, title: tab.title });
  }
  for (const tab of draftDoc.tabs) {
    const prev = tabsBefore.get(tab.id);
    if (prev && prev.title !== tab.title) {
      changes.push({ type: 'tab_renamed', id: tab.id, title: tab.title, from: prev.title });
    }
  }

  // ---- widget items ----
  const publishedWidgets = publishedDoc.items.filter((item) => !isTextItem(item));
  const draftWidgets = draftDoc.items.filter((item) => !isTextItem(item));

  const before = new Map(publishedWidgets.map((item) => [item.widget, item]));
  const after = new Map(draftWidgets.map((item) => [item.widget, item]));

  for (const item of draftWidgets) {
    if (!before.has(item.widget)) changes.push({ type: 'widget_added', widget: item.widget });
  }
  for (const item of publishedWidgets) {
    if (!after.has(item.widget)) changes.push({ type: 'widget_removed', widget: item.widget });
  }
  for (const item of draftWidgets) {
    const prev = before.get(item.widget);
    if (!prev) continue;
    // A tab change IS a move: the cell is not where it was.
    if (prev.x !== item.x || prev.y !== item.y || prev.tabId !== item.tabId) {
      changes.push({
        type: 'widget_moved',
        widget: item.widget,
        from: { x: prev.x, y: prev.y },
        to: { x: item.x, y: item.y },
      });
    }
    if (prev.w !== item.w || prev.h !== item.h) {
      changes.push({
        type: 'widget_resized',
        widget: item.widget,
        from: { w: prev.w, h: prev.h },
        to: { w: item.w, h: item.h },
      });
    }
    const names = (one: typeof item) => (one.with ?? []).map(({ widget }) => widget);
    if (canonical([prev.style, names(prev)]) !== canonical([item.style, names(item)])) {
      changes.push({ type: 'widget_changed', widget: item.widget });
    }
  }

  // ---- text cards ----
  const textBefore = new Map(publishedDoc.items.filter(isTextItem).map((item) => [item.id, item]));
  const textAfter = new Map(draftDoc.items.filter(isTextItem).map((item) => [item.id, item]));

  for (const [id, item] of textAfter) {
    if (!textBefore.has(id)) changes.push({ type: 'text_added', id, title: textTitle(item) });
  }
  for (const [id, item] of textBefore) {
    if (!textAfter.has(id)) changes.push({ type: 'text_removed', id, title: textTitle(item) });
  }
  for (const [id, item] of textAfter) {
    const prev = textBefore.get(id);
    // One change type for a text card: content, variant, geometry and tab all
    // mean the same thing to the reader — "this note is different now".
    if (prev && canonical(prev) !== canonical(item)) {
      changes.push({ type: 'text_changed', id, title: textTitle(item) });
    }
  }

  const beforeFilters = new Map(published.filters.map((def) => [def.key, def]));
  const afterFilters = new Map(draft.filters.map((def) => [def.key, def]));

  for (const def of draft.filters) {
    if (!beforeFilters.has(def.key)) changes.push({ type: 'filter_added', key: def.key });
  }
  for (const def of published.filters) {
    if (!afterFilters.has(def.key)) changes.push({ type: 'filter_removed', key: def.key });
  }
  for (const def of draft.filters) {
    const prev = beforeFilters.get(def.key);
    if (!prev) continue;
    if (canonical(prev) !== canonical(def)) changes.push({ type: 'filter_changed', key: def.key });
  }

  if (canonical(publishedDoc.scenarios) !== canonical(draftDoc.scenarios)) {
    changes.push({ type: 'scenarios_changed' });
  }

  // Binding changes on surviving widgets → filter_changed(key, widget).
  const boundBefore = new Map(sourcesOf(publishedDoc).map((one) => [one.widget, one]));
  for (const item of sourcesOf(draftDoc)) {
    const prev = boundBefore.get(item.widget);
    if (!prev) continue;
    const keys = new Set([
      ...Object.keys(prev.bindings ?? {}),
      ...Object.keys(item.bindings ?? {}),
    ]);
    for (const key of keys) {
      if (!sameBinding(prev.bindings?.[key], item.bindings?.[key])) {
        changes.push({ type: 'filter_changed', key, widget: item.widget });
      }
    }
  }

  return changes;
}
