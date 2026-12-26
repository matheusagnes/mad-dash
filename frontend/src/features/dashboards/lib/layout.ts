// Mapping between the persisted layout document (backend shape — see
// backend/engine/dashboard) and the react-grid-layout Layout ({i,x,y,w,h}),
// plus the shape normalization every reader goes through.
//
// The server sends ONE of two shapes and both must keep working forever:
//   legacy  a bare item list `[{widget, x, y, w, h}, …]` — dashboards saved
//           before tabs existed, and every version snapshot frozen back then;
//   current `{tabs: [{id, title}], items: [{kind, …, tabId?}, …]}`.
// normalizeDoc() collapses both into the current one; `tabs: []` means a
// single implicit tab and no tab bar.
//
// Pure functions; RGL only ever sees geometry — bindings and text content
// survive round-trips by being re-attached from the previous document.
import type { Layout } from 'react-grid-layout';
import { type Source, sourcesIn } from '@/shared/layout/sources';
import {
  DESKTOP_COLUMNS,
  GRID_GAP as RESPONSIVE_GAP,
  GRID_ROW_HEIGHT as RESPONSIVE_ROW_HEIGHT,
} from '@/shared/layout/responsive';
import type {
  AnyLayoutItem,
  DashboardTab,
  LayoutBinding,
  LayoutDoc,
  LayoutItem,
  LayoutSource,
  TextItem,
} from '../types';

// Grid metrics come from the SHARED resolver: the studio, the embed iframe
// and the public page must agree on them or a published dashboard would not
// look the same in all three (src/shared/layout/responsive).
export const GRID_COLS = DESKTOP_COLUMNS;
export const GRID_ROW_HEIGHT = RESPONSIVE_ROW_HEIGHT;
export const GRID_GAP = RESPONSIVE_GAP;

export const MAX_TABS = 10;
export const MAX_TAB_TITLE = 60;
export const MAX_TEXT_LENGTH = 4000;
/** Of a text in a document. */
export const MAX_PASSAGE_LENGTH = 20_000;
export const MAX_TEXT_TITLE = 120;

/** Mirror of the tones of the server (= the block contract's CalloutIntent). */
export const TEXT_TONES = ['info', 'pos', 'warn', 'neg'] as const;

/** The most rows that a card is tall. */
export const MAX_ROWS = 40;

export const EMPTY_LAYOUT: LayoutDoc = { tabs: [], items: [] };

export function isTextItem(item: AnyLayoutItem): item is TextItem {
  return item.kind === 'text';
}

/** What is only made in the studio: the page of another system shows it, and does not change it. */
export function isOfStudio(item: TextItem): boolean {
  return ['image', 'page', 'sheet', 'live', 'action', 'records'].includes(item.variant);
}

export function isWidgetItem(item: AnyLayoutItem): item is LayoutItem {
  return item.kind !== 'text';
}

/** Grid identity of an item: the widget ulid, or `text:<id>` for a note. */
export function itemKey(item: AnyLayoutItem): string {
  return isTextItem(item) ? `text:${item.id}` : item.widget;
}

/** Either stored shape → the current document. Never mutates the input. */
export function normalizeDoc(layout: LayoutSource | null | undefined): LayoutDoc {
  if (Array.isArray(layout)) return { tabs: [], items: layout };
  if (!layout || typeof layout !== 'object') return EMPTY_LAYOUT;
  return {
    tabs: Array.isArray(layout.tabs) ? layout.tabs : [],
    items: Array.isArray(layout.items) ? layout.items : [],
    ...(layout.manualFilters === true ? { manualFilters: true } : {}),
    ...(layout.width === 'fixed' ? { width: 'fixed' } : {}),
    ...(layout.filterBar ? { filterBar: layout.filterBar } : {}),
    ...(layout.scenarios?.length ? { scenarios: layout.scenarios } : {}),
    ...(layout.form ? { form: layout.form } : {}),
    ...(layout.figures ? { figures: layout.figures } : {}),
  };
}

/** Every widget that is drawn somewhere, each one with its own bindings. */
export function sourcesOf(layout: LayoutSource | null | undefined): Array<Source<LayoutBinding>> {
  return sourcesIn(normalizeDoc(layout).items);
}

/** The items with one of those widgets changed, wherever it is drawn. */
export function changeSource(
  items: AnyLayoutItem[],
  widget: string,
  change: <S extends Source<LayoutBinding>>(source: S) => S,
): AnyLayoutItem[] {
  const each = <S extends Source<LayoutBinding>>(source: S) =>
    source.widget === widget ? change(source) : source;
  return items.map((item) => {
    if (isTextItem(item)) return item.spots ? { ...item, spots: item.spots.map(each) } : item;
    const own = each(item);
    return own.with ? { ...own, with: own.with.map(each) } : own;
  });
}

/** Widget items only — text cards reference nothing renderable. */
export function widgetItems(layout: LayoutSource | null | undefined): LayoutItem[] {
  return normalizeDoc(layout).items.filter(isWidgetItem);
}

/**
 * Items drawn on one tab. An item belongs to `tabId` when it names it — or,
 * when it names nothing (or an unknown tab), to the FIRST tab. That is what
 * makes adding a tab to a legacy dashboard non-destructive: its untagged items
 * stay visible on tab one instead of vanishing.
 */
export function itemsForTab(doc: LayoutDoc, tabId: string | null): AnyLayoutItem[] {
  if (doc.tabs.length === 0) return doc.items;
  const known = new Set(doc.tabs.map((tab) => tab.id));
  const isFirst = tabId === doc.tabs[0].id;
  return doc.items.filter((item) => {
    const owner = item.tabId !== undefined && known.has(item.tabId) ? item.tabId : null;
    return owner === null ? isFirst : owner === tabId;
  });
}

/** AnyLayoutItem[] → RGL Layout (i = itemKey). */
export function toGridLayout(items: AnyLayoutItem[]): Layout {
  return items.map((c) => ({ i: itemKey(c), x: c.x, y: c.y, w: c.w, h: c.h }));
}

/**
 * RGL Layout → items, preserving everything RGL knows nothing about (bindings,
 * text content, tabId) from the previous document. Grid entries that no longer
 * map to a known item are dropped: they can only come from a stale grid, and a
 * synthesized `{widget: 'text:x'}` would fail server validation.
 */
export function fromGridLayout(next: Layout, previous: AnyLayoutItem[]): AnyLayoutItem[] {
  const byKey = new Map(previous.map((c) => [itemKey(c), c]));
  const out: AnyLayoutItem[] = [];
  for (const g of next) {
    const prev = byKey.get(String(g.i));
    if (!prev) continue;
    out.push({ ...prev, x: g.x, y: g.y, w: g.w, h: g.h });
  }
  return out;
}

/**
 * Merges the geometry of ONE tab back into the whole document: the items of
 * other tabs are untouched, in their original order.
 */
export function mergeTabItems(
  doc: LayoutDoc,
  tabId: string | null,
  tabItems: AnyLayoutItem[],
): AnyLayoutItem[] {
  const onTab = new Set(itemsForTab(doc, tabId).map(itemKey));
  const updated = new Map(tabItems.map((item) => [itemKey(item), item]));
  return doc.items.flatMap((item) => {
    const key = itemKey(item);
    if (!onTab.has(key)) return [item];
    const next = updated.get(key);
    // Dropped from the grid (removed while dragging) → drop from the document.
    return next ? [next] : [];
  });
}

/** Bottom of the stack for the items of one tab (next free row). */
export function nextY(items: AnyLayoutItem[]): number {
  return items.reduce((m, c) => Math.max(m, c.y + c.h), 0);
}

/**
 * Appends a widget at the bottom of the ACTIVE tab, alternating left/right
 * column when the last row has room; otherwise starts a new row. No-op when already present
 * anywhere in the document — a widget is placed once per dashboard.
 */
export function appendWidget(
  doc: LayoutDoc,
  widgetUlid: string,
  tabId?: string | null,
): AnyLayoutItem[] {
  if (sourcesIn(doc.items).some((one) => one.widget === widgetUlid)) return doc.items;
  const onTab = itemsForTab(doc, tabId ?? null);
  const last = [...onTab].sort((a, b) => a.y - b.y || a.x - b.x).at(-1);
  const beside = last ? { x: last.x + last.w, y: last.y, w: 6, h: 4 } : null;
  const fits =
    beside &&
    beside.x + beside.w <= GRID_COLS &&
    !onTab.some(
      (item) =>
        beside.x < item.x + item.w &&
        beside.x + beside.w > item.x &&
        beside.y < item.y + item.h &&
        beside.y + beside.h > item.y,
    );
  return [
    ...doc.items,
    {
      widget: widgetUlid,
      x: fits ? beside.x : 0,
      y: fits ? beside.y : nextY(onTab),
      w: 6,
      h: 4,
      ...(tabId ? { tabId } : {}),
    },
  ];
}

const SIZES: Record<TextItem['variant'], { w: number; h: number }> = {
  text: { w: 12, h: 2 },
  heading: { w: 12, h: 1 },
  callout: { w: 12, h: 2 },
  link: { w: 4, h: 1 },
  image: { w: 4, h: 3 },
  action: { w: 3, h: 1 },
  records: { w: 12, h: 6 },
  page: { w: 12, h: 6 },
  sheet: { w: 6, h: 4 },
  live: { w: 6, h: 3 },
  html: { w: 6, h: 4 },
};

/** The parts of a document one under the other, in the order that they have. */
export function inColumn(items: AnyLayoutItem[]): AnyLayoutItem[] {
  let top = 0;
  return items.map((item) => {
    const placed = { ...item, x: 0, y: top, w: GRID_COLS };
    top += item.h;
    return placed;
  });
}

/** Full-width text/heading/callout card appended at the bottom of the active tab. */
export function appendTextItem(
  doc: LayoutDoc,
  variant: TextItem['variant'],
  text: string,
  tabId?: string | null,
  more: Pick<
    TextItem,
    | 'tone'
    | 'title'
    | 'dashboard'
    | 'url'
    | 'picture'
    | 'spots'
    | 'write'
    | 'limits'
    | 'sheet'
    | 'block'
    | 'live'
    | 'html'
    | 'cards'
  > = {},
): AnyLayoutItem[] {
  const onTab = itemsForTab(doc, tabId ?? null);
  const { tone = 'info', ...rest } = more;
  return [
    ...doc.items,
    {
      kind: 'text',
      id: newItemId('txt'),
      text,
      variant,
      // `tone` is callout-only server-side; sending it on another variant would
      // just be dropped, so don't write it.
      ...(variant === 'callout' ? { tone } : {}),
      ...rest,
      x: 0,
      y: nextY(onTab),
      ...SIZES[variant],
      ...(tabId ? { tabId } : {}),
    },
  ];
}

/**
 * Client-minted id for a tab or a text card. Must match the server's
 * `[A-Za-z0-9_-]{1,64}` — base36 time + randomness keeps it
 * short, sortable and collision-free within one document.
 */
export function newItemId(prefix: string): string {
  const random = Math.random().toString(36).slice(2, 8);
  return `${prefix}-${Date.now().toString(36)}${random}`;
}

/**
 * Ensures the document has explicit tabs so a SECOND one can be added: a
 * legacy/implicit document materializes tab one, and every untagged item is
 * pinned to it (they were already drawn there — this only writes it down).
 */
export function materializeTabs(doc: LayoutDoc, firstTitle: string): LayoutDoc {
  if (doc.tabs.length > 0) return doc;
  const first: DashboardTab = { id: newItemId('tab'), title: firstTitle };
  return {
    tabs: [first],
    items: doc.items.map((item) => ({ ...item, tabId: first.id })),
  };
}
