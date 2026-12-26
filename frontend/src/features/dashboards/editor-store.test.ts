import { beforeEach, describe, expect, it } from 'vitest';
import { useEditorStore } from './editor-store';
import { isWidgetItem } from './lib/layout';
import { sectionItems } from './lib/sections';
import type { AnyLayoutItem, LayoutItem, TextItem } from './types';

const layout: LayoutItem[] = [
  { widget: 'w1', x: 0, y: 0, w: 6, h: 4 },
  { widget: 'w2', x: 6, y: 0, w: 6, h: 4 },
];

/** Widget ulids of the current draft, in document order. */
const widgetsOf = (items: AnyLayoutItem[] | null): string[] =>
  (items ?? []).filter(isWidgetItem).map((item) => item.widget);

const textCards = (items: AnyLayoutItem[] | null): TextItem[] =>
  (items ?? []).filter((item): item is TextItem => item.kind === 'text');

const reset = () =>
  useEditorStore.setState({
    dashboardUlid: null,
    draftLayout: null,
    draftTabs: [],
    activeTabId: null,
    editBackup: null,
    revision: 0,
    savedRevision: 0,
    dirty: false,
    saving: false,
    lastSavedAt: null,
    filterValues: {},
    drillStack: [],
    fullscreenId: null,
  });

beforeEach(reset);

describe('enterEdit / cancelEdit', () => {
  it('snapshots the layout on enter; the backup is an independent copy', () => {
    useEditorStore.getState().enterEdit('d1', layout);
    const s = useEditorStore.getState();
    expect(s.dashboardUlid).toBe('d1');
    expect(s.draftLayout).toEqual(layout);
    // The backup is the whole DOCUMENT (tabs + items), deep-copied.
    expect(s.editBackup).toEqual({ tabs: [], items: layout });
    expect(s.editBackup?.items).not.toBe(layout);
    expect(s.dirty).toBe(false);

    // mutating the draft must never leak into the backup
    s.removeWidget('w2');
    expect(useEditorStore.getState().editBackup).toEqual({ tabs: [], items: layout });
  });

  it('cancelEdit restores the snapshot, returns it for persistence, clears dirty', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    s.removeWidget('w1');
    expect(useEditorStore.getState().dirty).toBe(true);

    const restored = useEditorStore.getState().cancelEdit();
    // The restoration is the whole DOCUMENT — the caller PATCHes it as-is.
    expect(restored).toEqual({ tabs: [], items: layout });
    expect(useEditorStore.getState().draftLayout).toEqual(layout);
    expect(useEditorStore.getState().dirty).toBe(false);
    expect(useEditorStore.getState().editBackup).toBeNull();
  });

  it('cancelEdit without a backup is a null no-op', () => {
    expect(useEditorStore.getState().cancelEdit()).toBeNull();
  });
});

describe('layout actions', () => {
  it('enterEdit accepts BOTH stored shapes', () => {
    const s = useEditorStore.getState();

    // Legacy: a bare item list, no tabs, no tab bar.
    s.enterEdit('d1', layout);
    expect(useEditorStore.getState().draftTabs).toEqual([]);
    expect(useEditorStore.getState().activeTabId).toBeNull();
    expect(useEditorStore.getState().draftDoc()).toEqual({ tabs: [], items: layout });

    // Current: {tabs, items} — the first tab becomes active.
    const tabs = [
      { id: 't1', title: 'One' },
      { id: 't2', title: 'Two' },
    ];
    useEditorStore.getState().bindDashboard('d2');
    useEditorStore.getState().enterEdit('d2', { tabs, items: layout });
    expect(useEditorStore.getState().draftTabs).toEqual(tabs);
    expect(useEditorStore.getState().activeTabId).toBe('t1');
  });

  it('applyLayout marks dirty and bumps the revision; ignored outside edit mode', () => {
    const s = useEditorStore.getState();
    s.applyLayout(layout); // not editing yet
    expect(useEditorStore.getState().draftLayout).toBeNull();

    s.enterEdit('d1', layout);
    const moved = [{ ...layout[0], x: 3 }, layout[1]];
    useEditorStore.getState().applyLayout(moved);
    expect(useEditorStore.getState().draftLayout).toEqual(moved);
    expect(useEditorStore.getState().dirty).toBe(true);
    expect(useEditorStore.getState().revision).toBe(1);
  });

  it('addWidget dedups: adding an existing widget changes nothing', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().addWidget('w1');
    expect(useEditorStore.getState().draftLayout).toHaveLength(2);
    expect(useEditorStore.getState().dirty).toBe(false);

    useEditorStore.getState().addWidget('w3');
    const after = useEditorStore.getState();
    expect(after.draftLayout).toHaveLength(3);
    expect(widgetsOf(after.draftLayout).at(-1)).toBe('w3');
    expect(after.dirty).toBe(true);
  });

  it('removeWidget drops the item; unknown widgets change nothing', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().removeWidget('nope');
    expect(useEditorStore.getState().dirty).toBe(false);
    useEditorStore.getState().removeWidget('w2');
    expect(widgetsOf(useEditorStore.getState().draftLayout)).toEqual(['w1']);
    expect(useEditorStore.getState().dirty).toBe(true);
  });
});

describe('save bookkeeping', () => {
  it('a save that captured an old revision keeps newer edits dirty', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().addWidget('w3'); // revision 1
    const captured = useEditorStore.getState().revision;
    useEditorStore.getState().markSaving();
    useEditorStore.getState().addWidget('w4'); // revision 2, while "in flight"
    useEditorStore.getState().markSaved(captured);

    const after = useEditorStore.getState();
    expect(after.saving).toBe(false);
    expect(after.lastSavedAt).not.toBeNull();
    expect(after.dirty).toBe(true); // w4 still unsaved

    useEditorStore.getState().markSaved(after.revision);
    expect(useEditorStore.getState().dirty).toBe(false);
  });
});

describe('filters + fullscreen session state', () => {
  it('setFilters/clearFilters and fullscreen toggling', () => {
    const s = useEditorStore.getState();
    s.setFilters({ country: 'BR' });
    s.setFilters({ q: 'acme' });
    expect(useEditorStore.getState().filterValues).toEqual({ country: 'BR', q: 'acme' });
    useEditorStore.getState().clearFilters();
    expect(useEditorStore.getState().filterValues).toEqual({});

    s.openFullscreen('w1');
    expect(useEditorStore.getState().fullscreenId).toBe('w1');
    s.closeFullscreen();
    expect(useEditorStore.getState().fullscreenId).toBeNull();
  });

  it('bindDashboard clears per-dashboard state only when the ulid changes', () => {
    const s = useEditorStore.getState();
    s.bindDashboard('d1');
    s.setFilters({ country: 'BR' });
    s.bindDashboard('d1'); // same dashboard — state survives
    expect(useEditorStore.getState().filterValues).toEqual({ country: 'BR' });
    s.bindDashboard('d2');
    expect(useEditorStore.getState().filterValues).toEqual({});
    expect(useEditorStore.getState().dashboardUlid).toBe('d2');
  });
});

describe('drill stack', () => {
  it('pushDrill applies the filters and stacks chips; re-drill refreshes in place', () => {
    useEditorStore.getState().pushDrill([{ key: 'country', value: 'BR', label: 'Country' }]);
    useEditorStore.getState().pushDrill([{ key: 'status', value: 'paid' }]);
    expect(useEditorStore.getState().filterValues).toEqual({ country: 'BR', status: 'paid' });
    expect(useEditorStore.getState().drillStack.map((c) => c.key)).toEqual(['country', 'status']);

    // Clicking another point of the same dimension replaces the chip, no dupes.
    useEditorStore.getState().pushDrill([{ key: 'country', value: 'DE', label: 'Country' }]);
    const s = useEditorStore.getState();
    expect(s.filterValues.country).toBe('DE');
    expect(s.drillStack.map((c) => `${c.key}=${c.value}`)).toEqual(['status=paid', 'country=DE']);
  });

  it('popDrill removes one chip and clears its filter to "" (not the default)', () => {
    useEditorStore.getState().pushDrill([
      { key: 'country', value: 'BR' },
      { key: 'status', value: 'paid' },
    ]);
    useEditorStore.getState().popDrill('country');
    const s = useEditorStore.getState();
    expect(s.drillStack.map((c) => c.key)).toEqual(['status']);
    expect(s.filterValues).toEqual({ country: '', status: 'paid' });
  });

  it('clearDrill clears every drill filter; clearFilters resets the stack too', () => {
    useEditorStore.getState().setFilters({ manual: 'x' });
    useEditorStore.getState().pushDrill([{ key: 'country', value: 'BR' }]);
    useEditorStore.getState().clearDrill();
    expect(useEditorStore.getState().filterValues).toEqual({ manual: 'x', country: '' });
    expect(useEditorStore.getState().drillStack).toEqual([]);

    useEditorStore.getState().pushDrill([{ key: 'country', value: 'BR' }]);
    useEditorStore.getState().clearFilters();
    expect(useEditorStore.getState().drillStack).toEqual([]);
  });

  it('bindDashboard resets the drill stack with the rest of the session state', () => {
    useEditorStore.getState().bindDashboard('d1');
    useEditorStore.getState().pushDrill([{ key: 'country', value: 'BR' }]);
    useEditorStore.getState().bindDashboard('d2');
    expect(useEditorStore.getState().drillStack).toEqual([]);
    expect(useEditorStore.getState().filterValues).toEqual({});
  });
});

describe('text cards', () => {
  it('adds, edits and removes a card without touching the widgets', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);

    useEditorStore.getState().addTextItem('heading', '## Vendas');
    const added = textCards(useEditorStore.getState().draftLayout);
    expect(added).toHaveLength(1);
    expect(added[0].variant).toBe('heading');
    expect(useEditorStore.getState().dirty).toBe(true);
    expect(widgetsOf(useEditorStore.getState().draftLayout)).toEqual(['w1', 'w2']);

    useEditorStore.getState().updateTextItem(added[0].id, { text: '## Receita' });
    expect(textCards(useEditorStore.getState().draftLayout)[0].text).toBe('## Receita');

    // Unknown ids never mutate anything.
    const revision = useEditorStore.getState().revision;
    useEditorStore.getState().updateTextItem('nope', { text: 'x' });
    useEditorStore.getState().removeTextItem('nope');
    expect(useEditorStore.getState().revision).toBe(revision);

    useEditorStore.getState().removeTextItem(added[0].id);
    expect(textCards(useEditorStore.getState().draftLayout)).toEqual([]);
    expect(widgetsOf(useEditorStore.getState().draftLayout)).toEqual(['w1', 'w2']);
  });

  it('removeWidget never removes a text card (and vice versa)', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().addTextItem('text', 'nota');
    const card = textCards(useEditorStore.getState().draftLayout)[0];

    useEditorStore.getState().removeWidget('w1');
    expect(textCards(useEditorStore.getState().draftLayout).map((c) => c.id)).toEqual([card.id]);
  });
});

describe('tabs', () => {
  it('addTab materializes tab one first, then appends and activates', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout); // legacy: no tabs

    useEditorStore.getState().addTab('Detalhe', 'Aba 1');
    const after = useEditorStore.getState();
    expect(after.draftTabs).toHaveLength(2);
    expect(after.draftTabs[0].title).toBe('Aba 1');
    expect(after.draftTabs[1].title).toBe('Detalhe');
    expect(after.activeTabId).toBe(after.draftTabs[1].id);
    // Existing items were pinned to tab one — never orphaned.
    expect(after.draftLayout?.every((item) => item.tabId === after.draftTabs[0].id)).toBe(true);
  });

  it('new items land on the ACTIVE tab', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().addTab('Detalhe', 'Aba 1');
    const second = useEditorStore.getState().draftTabs[1].id;

    useEditorStore.getState().addWidget('w3');
    useEditorStore.getState().addTextItem('text', 'nota');
    const items = useEditorStore.getState().draftLayout ?? [];
    expect(items.at(-2)?.tabId).toBe(second);
    expect(items.at(-1)?.tabId).toBe(second);
  });

  it('removeTab moves its items to the first tab instead of deleting them', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().addTab('Detalhe', 'Aba 1');
    const [first, second] = useEditorStore.getState().draftTabs;
    useEditorStore.getState().addWidget('w3');

    useEditorStore.getState().removeTab(second.id);
    const after = useEditorStore.getState();
    expect(after.draftTabs.map((tab) => tab.id)).toEqual([first.id]);
    expect(widgetsOf(after.draftLayout)).toEqual(['w1', 'w2', 'w3']);
    expect(after.draftLayout?.every((item) => item.tabId === first.id)).toBe(true);
    expect(after.activeTabId).toBe(first.id);
  });

  it('the last tab cannot be removed', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().addTab('Detalhe', 'Aba 1');
    const [first, second] = useEditorStore.getState().draftTabs;
    useEditorStore.getState().removeTab(second.id);
    useEditorStore.getState().removeTab(first.id);
    expect(useEditorStore.getState().draftTabs).toHaveLength(1);
  });

  it('renameTab and moveTab reorder in place; no-ops stay clean', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().addTab('Detalhe', 'Aba 1');
    const [first, second] = useEditorStore.getState().draftTabs;

    useEditorStore.getState().renameTab(second.id, 'Resumo');
    expect(useEditorStore.getState().draftTabs[1].title).toBe('Resumo');

    useEditorStore.getState().moveTab(second.id, -1);
    expect(useEditorStore.getState().draftTabs.map((tab) => tab.id)).toEqual([second.id, first.id]);

    const revision = useEditorStore.getState().revision;
    useEditorStore.getState().moveTab(second.id, -1); // already leftmost
    useEditorStore.getState().renameTab(second.id, 'Resumo'); // same title
    expect(useEditorStore.getState().revision).toBe(revision);
  });

  it('applyLayout only rewrites the ACTIVE tab', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    useEditorStore.getState().addTab('Detalhe', 'Aba 1');
    const [first, second] = useEditorStore.getState().draftTabs;
    useEditorStore.getState().addWidget('w3'); // lands on tab two

    // Editing tab two must not touch the two widgets sitting on tab one.
    useEditorStore.getState().setActiveTab(second.id);
    useEditorStore
      .getState()
      .applyLayout([{ widget: 'w3', x: 6, y: 9, w: 6, h: 4, tabId: second.id }]);

    const items = useEditorStore.getState().draftLayout ?? [];
    expect(widgetsOf(items)).toEqual(['w1', 'w2', 'w3']);
    expect(items.filter((item) => item.tabId === first.id).map((item) => item.y)).toEqual([0, 0]);
    expect(items.at(-1)?.y).toBe(9);
  });
});

describe('updateWidgetStyle (per-placement override)', () => {
  beforeEach(() => {
    useEditorStore.getState().enterEdit('d1', layout);
  });

  it('merges a patch onto the addressed item only', () => {
    useEditorStore.getState().updateWidgetStyle('w1', { accent: 'var(--c-3)' });
    useEditorStore.getState().updateWidgetStyle('w1', { variant: 'kpi' });

    const items = (useEditorStore.getState().draftLayout ?? []).filter(isWidgetItem);
    expect(items[0].style).toEqual({ accent: 'var(--c-3)', variant: 'kpi' });
    expect(items[1].style).toBeUndefined();
  });

  it('removes a key set back to undefined, and the whole style once empty', () => {
    const s = () => (useEditorStore.getState().draftLayout ?? []).filter(isWidgetItem)[0];

    useEditorStore.getState().updateWidgetStyle('w1', { accent: '#abcdef', hideTitle: true });
    useEditorStore.getState().updateWidgetStyle('w1', { accent: undefined });
    expect(s().style).toEqual({ hideTitle: true });

    // Emptying it must leave NO key: the server omits an empty style too,
    // so the dashboard's content hash returns to its pre-override value.
    useEditorStore.getState().updateWidgetStyle('w1', { hideTitle: undefined });
    expect('style' in s()).toBe(false);
  });

  it('is a no-op for an unknown widget (no spurious revision bump)', () => {
    const revision = useEditorStore.getState().revision;
    useEditorStore.getState().updateWidgetStyle('nope', { accent: '#fff' });
    expect(useEditorStore.getState().revision).toBe(revision);
  });
});

describe('tabs with copies of cards', () => {
  const bound: LayoutItem = {
    widget: 'w1',
    x: 0,
    y: 0,
    w: 6,
    h: 4,
    bindings: { region: { target: 'field', field: 'region' } },
  };

  it('duplicates a tab with new cards and notes, which keep their filters', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', [bound, layout[1]!]);
    s.addTab('Two', 'One');
    s.setActiveTab(useEditorStore.getState().draftTabs[0]!.id);
    s.addTextItem('text', 'note');
    const [first] = useEditorStore.getState().draftTabs;
    // The second card is not among the copies: the author may not know of it.
    s.duplicateTab(first!.id, 'One again', { w1: 'copy' });

    const { draftTabs, draftLayout, activeTabId } = useEditorStore.getState();
    expect(draftTabs.map(({ title }) => title)).toEqual(['One', 'One again', 'Two']);
    expect(activeTabId).toBe(draftTabs[1]!.id);
    const there = draftLayout!.filter(({ tabId }) => tabId === activeTabId);
    expect(there[0]).toMatchObject({ widget: 'copy', x: 0, y: 0, bindings: bound.bindings });
    expect(there).toHaveLength(2);
    expect(new Set(textCards(draftLayout).map(({ id }) => id)).size).toBe(2);
  });

  it('moves a card to the end of another tab with its filters', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', [bound, layout[1]!]);
    s.addTab('Two', 'One');
    s.addWidget('w3');
    const target = useEditorStore.getState().activeTabId!;
    s.moveToTab('w1', target);
    expect(
      useEditorStore
        .getState()
        .draftLayout!.find((item) => isWidgetItem(item) && item.widget === 'w1'),
    ).toEqual({ ...bound, tabId: target, y: 4 });
  });

  it('puts a section after what is in the tab, and keeps the width in the document', () => {
    const s = useEditorStore.getState();
    s.enterEdit('d1', layout);
    s.addItems(sectionItems('compare', 'Regions', ['w3', undefined]));
    s.setWidth('fixed');
    const doc = useEditorStore.getState().draftDoc();
    expect(doc.width).toBe('fixed');
    expect(doc.items.slice(2)).toMatchObject([
      { variant: 'heading', text: 'Regions', y: 4 },
      { widget: 'w3', x: 0, y: 5, w: 6, h: 5 },
    ]);
    s.setWidth(undefined);
    expect(useEditorStore.getState().draftDoc()).not.toHaveProperty('width');
  });
});
