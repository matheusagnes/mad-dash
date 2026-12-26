// Dashboard editor state (zustand). ONLY client-side editing/session state
// lives here — server data (dashboard document, rendered blocks) stays in the
// TanStack Query cache. The store tracks:
//   - the draft layout being edited: `draftLayout` (every item, all tabs) plus
//     `draftTabs` and the `activeTabId` the canvas is showing, and the
//     snapshot taken on entering edit mode, restored by "Discard",
//   - dirty/saving bookkeeping for the debounced autosave (revision counters
//     make an in-flight save safe against concurrent edits),
//   - session-only filter values and the fullscreen widget id.
//
// The layout the editor RECEIVES may be either stored shape (legacy list or
// {tabs, items}); enterEdit normalizes once and the store speaks the current
// document from then on. Filters and the drill stack stay GLOBAL across tabs.
import type { KeptReading } from './lib/reader';
import { create } from 'zustand';
import { onSessionReset } from '@/lib/session-lifecycle';
import { figureKey } from './lib/figures';
import { geometryError, sameGeometry, type CardGeometry, type GeometryError } from './lib/geometry';
import {
  appendTextItem,
  appendWidget,
  isWidgetItem,
  itemKey,
  inColumn,
  itemsForTab,
  materializeTabs,
  MAX_ROWS,
  MAX_TABS,
  mergeTabItems,
  newItemId,
  nextY,
  normalizeDoc,
} from './lib/layout';
import type { CardStyle } from '@/shared/blocks/card-style';
import type { TabIcon } from '@/shared/icons/tab-icons';
import type { Source } from '@/shared/layout/sources';
import type {
  AnyLayoutItem,
  DashboardTab,
  LayoutBinding,
  LayoutDoc,
  LayoutItem,
  LayoutSource,
  TextItem,
} from './types';

/** One applied drill filter, shown as a removable breadcrumb chip. */
export interface DrillCrumb {
  key: string;
  value: string;
  /** Display label for the filter key (falls back to the key). */
  label?: string;
}

interface EditorState {
  /** Dashboard this state belongs to (view or edit page). */
  dashboardUlid: string | null;

  /** Every item being edited, all tabs (null = not in edit mode). */
  draftLayout: AnyLayoutItem[] | null;
  /** Declared tabs; [] = one implicit tab (no tab bar). */
  draftTabs: DashboardTab[];
  /** The reader applies the filters with a button. */
  draftManualFilters: boolean;
  draftWidth: LayoutDoc['width'];
  draftFilterBar: LayoutDoc['filterBar'];
  draftScenarios: LayoutDoc['scenarios'];
  /** Whether it is a document, and the questions that its texts have numbers of. */
  draftWords: Pick<LayoutDoc, 'form' | 'figures'>;
  /** The part of a document that new ones go after: null is its beginning, undefined its end. */
  insertAfter?: string | null;
  /** Tab the canvas is showing (null = the implicit single tab). */
  activeTabId: string | null;
  /** Snapshot taken on enterEdit — "Discard" restores (and persists) it. */
  editBackup: LayoutDoc | null;

  /** Bumped on every layout change; savedRevision trails it. */
  editSession: number;
  saveError: 'save' | 'restore' | null;
  revision: number;
  savedRevision: number;
  /** revision > savedRevision — there are changes the server hasn't seen. */
  dirty: boolean;
  saving: boolean;
  lastSavedAt: number | null;

  /** Applied dashboard filter values (key → value). Session-only, cross-tab. */
  filterValues: Record<string, string>;

  /** How the person reads each table of this dashboard, by widget. */
  readings: Record<string, KeptReading>;

  /** Filters applied by drill-down clicks, in click order (breadcrumb chips). */
  drillStack: DrillCrumb[];

  /** The filters of the last visit were put back, or something else came first. */
  filtersStarted: boolean;

  /** Widget expanded fullscreen (null = closed). */
  fullscreenId: string | null;

  /** Rebind the store to a dashboard; clears per-dashboard session state. */
  bindDashboard: (ulid: string) => void;

  enterEdit: (ulid: string, layout: LayoutSource) => void;
  /** Leaves edit mode without touching the layout (autosave already ran). */
  exitEdit: () => void;
  /**
   * Restores the entry snapshot locally. The autosave controller calls this
   * only after the server acknowledges restoration behind earlier writes.
   */
  cancelEdit: () => LayoutDoc | null;

  /** The document as it would be persisted right now. */
  draftDoc: () => LayoutDoc;

  /** Replaces the items of the ACTIVE tab (RGL geometry round-trip). */
  applyLayout: (items: AnyLayoutItem[]) => void;
  updateItemGeometry: (
    key: string,
    geometry: CardGeometry,
    expected: { session: number; item: AnyLayoutItem },
  ) => GeometryError | null;
  /** Replaces the WHOLE item list (bindings editor, assistant re-seed). */
  applyAllItems: (
    items: AnyLayoutItem[],
    filters?: Pick<LayoutDoc, 'manualFilters' | 'filterBar' | 'scenarios' | 'figures'>,
  ) => void;
  addWidget: (widgetUlid: string) => void;
  /** Puts cards at the end of the active tab, one next to the other as they come. */
  addItems: (items: AnyLayoutItem[]) => void;
  setWidth: (width: LayoutDoc['width']) => void;
  removeWidget: (widgetUlid: string) => void;
  /** The other widgets that are drawn in the same chart. */
  setCardWidgets: (widgetUlid: string, others: Array<Source<LayoutBinding>>) => void;
  /** Merge a per-placement style patch; a key set to undefined is REMOVED. */
  updateWidgetStyle: (widgetUlid: string, patch: Partial<CardStyle>) => void;

  addTextItem: (
    variant: TextItem['variant'],
    text: string,
    more?: Pick<
      TextItem,
      | 'tone'
      | 'title'
      | 'dashboard'
      | 'url'
      | 'write'
      | 'limits'
      | 'sheet'
      | 'block'
      | 'live'
      | 'html'
      | 'cards'
    >,
  ) => void;
  updateTextItem: (
    id: string,
    patch: Partial<
      Pick<
        TextItem,
        | 'text'
        | 'variant'
        | 'tone'
        | 'title'
        | 'dashboard'
        | 'url'
        | 'write'
        | 'limits'
        | 'sheet'
        | 'block'
        | 'live'
        | 'html'
        | 'cards'
      >
    >,
  ) => void;
  removeTextItem: (id: string) => void;
  /** The name of a question in the texts. It gets one the first time. */
  cite: (widgetUlid: string, name: string) => string;
  setInsertAfter: (key: string | null | undefined) => void;
  /** Takes a part of a document up or down. */
  moveItem: (key: string, delta: -1 | 1) => void;
  /** Makes a card of a document taller or shorter. */
  growItem: (key: string, delta: -1 | 1) => void;

  setActiveTab: (tabId: string | null) => void;
  /** Appends a tab (materializing tab one first) and activates it. */
  addTab: (title: string, firstTitle: string) => void;
  renameTab: (tabId: string, title: string) => void;
  setTabIcon: (tabId: string, icon: TabIcon | undefined) => void;
  /** Deletes a tab; its items MOVE to the first surviving tab, never vanish. */
  removeTab: (tabId: string) => void;
  moveTab: (tabId: string, delta: -1 | 1) => void;
  /** A tab like another one, right after it. A dashboard has each card once, so the caller
   *  brings a new card for each of them. */
  duplicateTab: (tabId: string, title: string, copies: Record<string, string>) => void;
  /** Takes a card to the end of another tab, with its filters and its looks. */
  moveToTab: (key: string, tabId: string) => void;

  markSaving: () => void;
  /** `revision` = the revision the successful save captured. */
  markSaved: (revision: number) => void;
  markSaveFailed: (operation?: 'save' | 'restore') => void;

  /** Changes some filters together, so each card is asked for once. */
  setFilters: (changes: Record<string, string>) => void;
  clearFilters: () => void;
  /** What the person left the last time, once for each dashboard that is opened. */
  startFilters: (values: Record<string, string>) => void;
  /** What an address asks for, instead of what is chosen. */
  openFilters: (values: Record<string, string>) => void;

  /** Apply a drill click: sets the filters AND pushes/refreshes their chips. */
  pushDrill: (crumbs: DrillCrumb[]) => void;
  /** Remove one chip and clear its filter (chip ✕). */
  popDrill: (key: string) => void;
  /** Remove every chip and clear their filters ("All" crumb). */
  clearDrill: () => void;

  readTable: (widgetUlid: string, kept: KeptReading) => void;
  openFullscreen: (widgetUlid: string) => void;
  closeFullscreen: () => void;
}

const wordsOf = ({ form, figures }: LayoutDoc) => ({
  ...(form ? { form } : {}),
  ...(figures ? { figures } : {}),
});
const cloneItems = (items: AnyLayoutItem[]): AnyLayoutItem[] => items.map((item) => ({ ...item }));
const cloneDoc = (doc: LayoutDoc): LayoutDoc => ({
  ...doc,
  tabs: doc.tabs.map((tab) => ({ ...tab })),
  items: cloneItems(doc.items),
});

export const useEditorStore = create<EditorState>((set, get) => {
  /** Shared by every layout-mutating action. */
  const commitLayout = (items: AnyLayoutItem[], tabs?: DashboardTab[]) =>
    set((s) => ({
      draftLayout: s.draftWords.form === 'document' ? inColumn(items) : items,
      ...(tabs ? { draftTabs: tabs } : {}),
      revision: s.revision + 1,
      dirty: true,
      saveError: null,
    }));

  /** The current document, for the tab-aware helpers in lib/layout. */
  const doc = (): LayoutDoc => ({
    tabs: get().draftTabs,
    items: get().draftLayout ?? [],
    ...(get().draftManualFilters ? { manualFilters: true } : {}),
    ...(get().draftWidth ? { width: get().draftWidth } : {}),
    ...(get().draftFilterBar ? { filterBar: get().draftFilterBar } : {}),
    ...(get().draftScenarios ? { scenarios: get().draftScenarios } : {}),
    ...get().draftWords,
  });

  /** New parts of a document go after the one that the author chose, and the next ones after them. */
  const insert = (items: AnyLayoutItem[]) => {
    const { draftLayout, draftWords, insertAfter } = get();
    const before = draftLayout ?? [];
    const fresh = items.slice(before.length);
    if (draftWords.form !== 'document' || insertAfter === undefined || fresh.length === 0) {
      return commitLayout(items);
    }
    const at = before.findIndex((item) => itemKey(item) === insertAfter) + 1;
    set({ insertAfter: itemKey(fresh.at(-1)!) });
    commitLayout(before.toSpliced(at, 0, ...fresh));
  };

  return {
    dashboardUlid: null,
    draftLayout: null,
    draftTabs: [],
    draftManualFilters: false,
    draftWidth: undefined,
    draftFilterBar: undefined,
    draftScenarios: undefined,
    draftWords: {},
    activeTabId: null,
    editBackup: null,
    editSession: 0,
    saveError: null,
    revision: 0,
    savedRevision: 0,
    dirty: false,
    saving: false,
    lastSavedAt: null,
    filterValues: {},
    readings: {},
    drillStack: [],
    filtersStarted: false,
    fullscreenId: null,

    bindDashboard: (ulid) => {
      if (get().dashboardUlid === ulid) return;
      set({
        dashboardUlid: ulid,
        draftLayout: null,
        draftTabs: [],
        draftManualFilters: false,
        draftWidth: undefined,
        draftFilterBar: undefined,
        draftScenarios: undefined,
        draftWords: {},
        insertAfter: undefined,
        activeTabId: null,
        editBackup: null,
        editSession: get().editSession + 1,
        saveError: null,
        revision: 0,
        savedRevision: 0,
        dirty: false,
        saving: false,
        lastSavedAt: null,
        filterValues: {},
        readings: {},
        drillStack: [],
        filtersStarted: false,
        fullscreenId: null,
      });
    },

    enterEdit: (ulid, layout) => {
      const next = normalizeDoc(layout);
      get().bindDashboard(ulid);
      set({
        draftLayout: cloneItems(next.items),
        draftTabs: next.tabs.map((tab) => ({ ...tab })),
        draftManualFilters: next.manualFilters === true,
        draftWidth: next.width,
        draftFilterBar: next.filterBar,
        draftScenarios: next.scenarios,
        draftWords: wordsOf(next),
        insertAfter: undefined,
        activeTabId: next.tabs[0]?.id ?? null,
        editBackup: cloneDoc(next),
        editSession: get().editSession + 1,
        saveError: null,
        revision: 0,
        savedRevision: 0,
        dirty: false,
        saving: false,
        lastSavedAt: null,
        fullscreenId: null,
      });
    },

    exitEdit: () =>
      set({
        draftLayout: null,
        editBackup: null,
        dirty: false,
        saving: false,
        saveError: null,
        editSession: get().editSession + 1,
      }),

    cancelEdit: () => {
      const backup = get().editBackup;
      if (!backup) return null;
      const restored = cloneDoc(backup);
      // Not dirty: the caller persists the restoration explicitly.
      set({
        draftLayout: restored.items,
        draftTabs: restored.tabs,
        draftManualFilters: restored.manualFilters === true,
        draftWidth: restored.width,
        draftFilterBar: restored.filterBar,
        draftScenarios: restored.scenarios,
        draftWords: wordsOf(restored),
        activeTabId: restored.tabs[0]?.id ?? null,
        editBackup: null,
        dirty: false,
        saving: false,
        saveError: null,
        editSession: get().editSession + 1,
      });
      return restored;
    },

    draftDoc: doc,

    applyLayout: (items) => {
      if (get().draftLayout === null) return;
      const current = doc();
      const next = mergeTabItems(current, get().activeTabId, items);
      if (
        next.length === current.items.length &&
        next.every((item, index) => sameGeometry(item, current.items[index]))
      )
        return;
      commitLayout(next);
    },

    updateItemGeometry: (key, geometry, expected) => {
      const state = get();
      const current = doc();
      const item = current.items.find((item) => itemKey(item) === key);
      if (
        !item ||
        state.draftLayout === null ||
        state.editSession !== expected.session ||
        item.tabId !== expected.item.tabId ||
        !sameGeometry(item, expected.item)
      )
        return 'changed';
      if (sameGeometry(item, geometry)) return null;
      const error = geometryError(current, key, geometry);
      if (error) return error;
      commitLayout(
        current.items.map((item) =>
          itemKey(item) === key
            ? { ...item, x: geometry.x, y: geometry.y, w: geometry.w, h: geometry.h }
            : item,
        ),
      );
      return null;
    },

    applyAllItems: (items, filters) => {
      if (get().draftLayout === null) return;
      if (filters) {
        set({
          draftManualFilters: filters.manualFilters === true,
          draftFilterBar: filters.filterBar,
          draftScenarios: filters.scenarios,
          draftWords: { ...get().draftWords, ...(filters.figures && { figures: filters.figures }) },
        });
      }
      commitLayout(items);
    },

    addWidget: (widgetUlid) => {
      if (get().draftLayout === null) return;
      const current = doc();
      const next = appendWidget(current, widgetUlid, get().activeTabId);
      if (next === current.items) return; // dedup — already in the layout
      insert(next);
    },

    addItems: (items) => {
      if (get().draftLayout === null || items.length === 0) return;
      const tabId = get().activeTabId;
      const end = nextY(itemsForTab(doc(), tabId));
      commitLayout([
        ...doc().items,
        ...items.map((item) => ({ ...item, y: item.y + end, ...(tabId ? { tabId } : {}) })),
      ]);
    },

    setWidth: (width) => {
      if (get().draftLayout === null || get().draftWidth === width) return;
      set({ draftWidth: width });
      commitLayout(doc().items);
    },

    removeWidget: (widgetUlid) => {
      const draft = get().draftLayout;
      if (draft === null) return;
      if (!draft.some((c) => isWidgetItem(c) && c.widget === widgetUlid)) return;
      commitLayout(draft.filter((c) => !(isWidgetItem(c) && c.widget === widgetUlid)));
    },

    setCardWidgets: (widgetUlid, others) => {
      const draft = get().draftLayout;
      if (draft === null) return;
      commitLayout(
        draft.map((item) => {
          if (!isWidgetItem(item) || item.widget !== widgetUlid) return item;
          const changed = { ...item, with: others };
          if (others.length === 0) delete (changed as LayoutItem).with;
          return changed;
        }),
      );
    },

    addTextItem: (variant, text, more) => {
      if (get().draftLayout === null) return;
      insert(appendTextItem(doc(), variant, text, get().activeTabId, more));
    },

    updateWidgetStyle: (widgetUlid, patch) => {
      const draft = get().draftLayout;
      if (draft === null) return;
      let touched = false;
      const next = draft.map((item) => {
        if (!isWidgetItem(item) || item.widget !== widgetUlid) return item;
        touched = true;
        const style: Record<string, unknown> = { ...item.style };
        for (const [key, value] of Object.entries(patch)) {
          // Deleting on undefined (rather than storing it) is what makes
          // "reset" round-trip: an empty style is omitted by the server,
          // so the dashboard's content hash returns to its pre-override value.
          if (value === undefined) delete style[key];
          else style[key] = value;
        }
        // Rebuild without `style` so an emptied override leaves NO key behind:
        // the server omits it too, which is what lets the dashboard's
        // canonical content hash return to its pre-override value.
        const rest = { ...item };
        delete rest.style;

        return Object.keys(style).length ? { ...rest, style: style as CardStyle } : rest;
      });
      if (!touched) return;
      commitLayout(next);
    },

    updateTextItem: (id, patch) => {
      const draft = get().draftLayout;
      if (draft === null) return;
      let touched = false;
      const next = draft.map((item) => {
        if (item.kind !== 'text' || item.id !== id) return item;
        touched = true;
        const merged = { ...item, ...patch };
        // tone is of a callout, and title of a link, a sheet and a live card too. The sanitizer would drop them anyway;
        // dropping them here too keeps the draft byte-identical to what a
        // reload returns, so the dirty check does not flap.
        if (merged.variant !== 'callout') delete merged.tone;
        if (!['callout', 'link', 'page', 'sheet', 'live'].includes(merged.variant))
          delete merged.title;
        if (merged.dashboard === undefined) delete merged.dashboard;
        if (merged.url === undefined) delete merged.url;
        if (merged.picture === undefined) delete merged.picture;
        if (!merged.spots?.length) delete merged.spots;
        return merged;
      });
      if (!touched) return;
      commitLayout(next);
    },

    removeTextItem: (id) => {
      const draft = get().draftLayout;
      if (draft === null) return;
      const next = draft.filter((item) => !(item.kind === 'text' && item.id === id));
      if (next.length === draft.length) return;
      commitLayout(next);
    },

    cite: (widgetUlid, name) => {
      const { draftWords, draftLayout } = get();
      const figures = draftWords.figures ?? [];
      const known = figures.find((one) => one.widget === widgetUlid);
      if (known) return known.key;
      const key = figureKey(name, figures);
      set({ draftWords: { ...draftWords, figures: [...figures, { key, widget: widgetUlid }] } });
      commitLayout(draftLayout ?? []);
      return key;
    },

    setInsertAfter: (key) => set({ insertAfter: key }),

    moveItem: (key, delta) => {
      const items = get().draftLayout ?? [];
      const at = items.findIndex((item) => itemKey(item) === key);
      const to = at + delta;
      if (at < 0 || to < 0 || to >= items.length) return;
      commitLayout(items.toSpliced(at, 1).toSpliced(to, 0, items[at]!));
    },

    growItem: (key, delta) => {
      const items = get().draftLayout ?? [];
      commitLayout(
        items.map((item) =>
          itemKey(item) === key
            ? { ...item, h: Math.min(MAX_ROWS, Math.max(1, item.h + delta)) }
            : item,
        ),
      );
    },

    setActiveTab: (tabId) => set({ activeTabId: tabId }),

    addTab: (title, firstTitle) => {
      if (get().draftLayout === null) return;
      // A legacy/implicit document only grows tabs once tab ONE is written
      // down — otherwise its untagged items would look like they belong
      // everywhere (or nowhere).
      const base = materializeTabs(doc(), firstTitle);
      if (base.tabs.length >= MAX_TABS) return;
      const created = { id: newItemId('tab'), title };
      set({ activeTabId: created.id });
      commitLayout(base.items, [...base.tabs, created]);
    },

    renameTab: (tabId, title) => {
      const tabs = get().draftTabs;
      const target = tabs.find((tab) => tab.id === tabId);
      if (!target || target.title === title) return;
      commitLayout(
        get().draftLayout ?? [],
        tabs.map((tab) => (tab.id === tabId ? { ...tab, title } : tab)),
      );
    },

    setTabIcon: (tabId, icon) => {
      const tabs = get().draftTabs;
      const target = tabs.find((tab) => tab.id === tabId);
      if (!target || target.icon === icon) return;
      commitLayout(
        get().draftLayout ?? [],
        tabs.map((tab) => {
          if (tab.id !== tabId) return tab;
          // Clearing drops the key rather than storing undefined: the
          // sanitizer omits it too, so the document round-trips identically.
          const rest = { ...tab };
          delete rest.icon;

          return icon ? { ...rest, icon } : rest;
        }),
      );
    },

    removeTab: (tabId) => {
      const { draftTabs, draftLayout } = get();
      if (draftLayout === null || draftTabs.length <= 1) return;
      const tabs = draftTabs.filter((tab) => tab.id !== tabId);
      const fallback = tabs[0].id;
      // Items are RE-HOMED, never deleted with the tab: losing a widget to a
      // mis-clicked ✕ is not a trade this editor makes.
      const orphans = new Set(
        itemsForTab({ tabs: draftTabs, items: draftLayout }, tabId).map(itemKey),
      );
      const items = draftLayout.map((item) =>
        orphans.has(itemKey(item)) ? { ...item, tabId: fallback } : item,
      );
      if (get().activeTabId === tabId) set({ activeTabId: fallback });
      commitLayout(items, tabs);
    },

    moveTab: (tabId, delta) => {
      const tabs = get().draftTabs;
      const index = tabs.findIndex((tab) => tab.id === tabId);
      const to = index + delta;
      if (index < 0 || to < 0 || to >= tabs.length) return;
      const next = tabs.slice();
      [next[index], next[to]] = [next[to], next[index]];
      commitLayout(get().draftLayout ?? [], next);
    },

    duplicateTab: (tabId, title, copies) => {
      const { draftTabs, draftLayout } = get();
      const index = draftTabs.findIndex((tab) => tab.id === tabId);
      if (draftLayout === null || index < 0 || draftTabs.length >= MAX_TABS) return;
      const created = { ...draftTabs[index]!, id: newItemId('tab'), title };
      const items = itemsForTab(doc(), tabId).flatMap((item): AnyLayoutItem[] => {
        const copied = <S extends { widget: string }>(sources: S[] | undefined) =>
          sources?.flatMap((one) =>
            copies[one.widget] ? { ...one, widget: copies[one.widget]! } : [],
          );
        if (!isWidgetItem(item)) {
          const spots = copied(item.spots);
          return [{ ...item, ...(spots && { spots }), id: newItemId('txt'), tabId: created.id }];
        }
        const widget = copies[item.widget];
        const others = copied(item.with);
        return widget
          ? [{ ...item, widget, ...(others && { with: others }), tabId: created.id }]
          : [];
      });
      set({ activeTabId: created.id });
      commitLayout([...draftLayout, ...items], draftTabs.toSpliced(index + 1, 0, created));
    },

    moveToTab: (key, tabId) => {
      const { draftTabs, draftLayout } = get();
      if (draftLayout === null || !draftTabs.some((tab) => tab.id === tabId)) return;
      const end = nextY(itemsForTab(doc(), tabId));
      commitLayout(
        draftLayout.map((item) => (itemKey(item) === key ? { ...item, tabId, y: end } : item)),
      );
    },

    markSaving: () => set({ saving: true, saveError: null }),

    markSaved: (revision) =>
      set((s) => ({
        saving: false,
        lastSavedAt: Date.now(),
        saveError: null,
        savedRevision: Math.max(s.savedRevision, revision),
        // Edits made while the save was in flight keep the draft dirty.
        dirty: s.revision > Math.max(s.savedRevision, revision),
      })),

    markSaveFailed: (operation = 'save') =>
      set({ saving: false, dirty: true, saveError: operation }),

    setFilters: (changes) => set((s) => ({ filterValues: { ...s.filterValues, ...changes } })),

    startFilters: (values) =>
      set((s) => (s.filtersStarted ? s : { filterValues: values, filtersStarted: true })),

    openFilters: (values) => set({ filterValues: values, drillStack: [], filtersStarted: true }),

    clearFilters: () => set({ filterValues: {}, drillStack: [] }),

    pushDrill: (crumbs) =>
      set((s) => {
        const filterValues = { ...s.filterValues };
        // Re-drilling a key refreshes its chip in place (no duplicates).
        const drillStack = s.drillStack.filter((c) => !crumbs.some((n) => n.key === c.key));
        for (const crumb of crumbs) filterValues[crumb.key] = crumb.value;
        return { filterValues, drillStack: [...drillStack, ...crumbs], filtersStarted: true };
      }),

    popDrill: (key) =>
      set((s) => ({
        // '' = cleared (an absent key would re-apply the filter's default).
        filterValues: { ...s.filterValues, [key]: '' },
        drillStack: s.drillStack.filter((c) => c.key !== key),
      })),

    clearDrill: () =>
      set((s) => {
        const filterValues = { ...s.filterValues };
        for (const crumb of s.drillStack) filterValues[crumb.key] = '';
        return { filterValues, drillStack: [] };
      }),

    readTable: (widgetUlid, kept) =>
      set((s) => ({ readings: { ...s.readings, [widgetUlid]: kept } })),
    openFullscreen: (widgetUlid) => set({ fullscreenId: widgetUlid }),
    closeFullscreen: () => set({ fullscreenId: null }),
  };
});

// A different signed-in session must start without the previous draft or history.
onSessionReset(() => {
  useEditorStore.setState(
    { ...useEditorStore.getInitialState(), editSession: useEditorStore.getState().editSession + 1 },
    true,
  );
});
