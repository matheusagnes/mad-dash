// Layout-shape reading for the public page — this entry's OWN copy of the
// studio's normalizeDoc/itemsForTab (src/features/dashboards/lib/layout.ts),
// which it may not import (bundle isolation, enforced by
// scripts/check-shared-css.mjs). The embed entry keeps its own copy for the
// same reason: each standalone entry owns its module graph.
//
// A version snapshot is immutable, so BOTH shapes arrive here forever:
//   legacy  `[{widget, x, y, w, h}, …]` — published before tabs existed;
//   current `{tabs: [{id, title}], items: [...]}`.
// `tabs: []` means one implicit tab and no tab bar.
import { type Source, sourcesIn } from '@/shared/layout/sources';
import type {
  PublicAnyItem,
  PublicLayoutBinding,
  PublicLayoutDoc,
  PublicLayoutItem,
  PublicLayoutSource,
  PublicTextItem,
} from '../types';

export const EMPTY_LAYOUT: PublicLayoutDoc = { tabs: [], items: [] };

export function isTextItem(item: PublicAnyItem): item is PublicTextItem {
  return item.kind === 'text';
}

export function isWidgetItem(item: PublicAnyItem): item is PublicLayoutItem {
  return item.kind !== 'text';
}

/** Grid identity: the widget ulid, or `text:<id>` for a note. */
export function itemKey(item: PublicAnyItem): string {
  return isTextItem(item) ? `text:${item.id}` : item.widget;
}

/** Either stored shape → the current document. */
export function normalizeDoc(layout: PublicLayoutSource | null | undefined): PublicLayoutDoc {
  if (Array.isArray(layout)) return { tabs: [], items: layout };
  if (!layout || typeof layout !== 'object') return EMPTY_LAYOUT;
  return {
    tabs: Array.isArray(layout.tabs) ? layout.tabs : [],
    items: Array.isArray(layout.items) ? layout.items : [],
    ...(layout.manualFilters === true ? { manualFilters: true } : {}),
    ...(layout.width === 'fixed' ? { width: 'fixed' } : {}),
    ...(layout.filterBar ? { filterBar: layout.filterBar } : {}),
    ...(layout.scenarios ? { scenarios: layout.scenarios } : {}),
    ...(layout.form ? { form: layout.form } : {}),
    ...(layout.figures ? { figures: layout.figures } : {}),
  };
}

/** Every widget that is drawn somewhere, each one with its own bindings. */
export function sourcesOf(
  layout: PublicLayoutSource | null | undefined,
): Array<Source<PublicLayoutBinding>> {
  return sourcesIn(normalizeDoc(layout).items);
}

/** The cards across every tab. */
export function widgetItems(layout: PublicLayoutSource | null | undefined): PublicLayoutItem[] {
  return normalizeDoc(layout).items.filter(isWidgetItem);
}

/**
 * Items drawn on one tab. Untagged items (legacy) and items pointing at a tab
 * that no longer exists fall back to the FIRST tab, never to nowhere.
 */
export function itemsForTab(doc: PublicLayoutDoc, tabId: string | null): PublicAnyItem[] {
  if (doc.tabs.length === 0) return doc.items;
  const known = new Set(doc.tabs.map((tab) => tab.id));
  const isFirst = tabId === doc.tabs[0].id;
  return doc.items.filter((item) => {
    const owner = item.tabId !== undefined && known.has(item.tabId) ? item.tabId : null;
    return owner === null ? isFirst : owner === tabId;
  });
}
