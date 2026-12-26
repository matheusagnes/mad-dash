import { describe, expect, it } from 'vitest';
import type { AnyLayoutItem, LayoutDoc, LayoutItem, TextItem } from '../types';
import {
  appendTextItem,
  appendWidget,
  fromGridLayout,
  isOfStudio,
  itemKey,
  itemsForTab,
  materializeTabs,
  mergeTabItems,
  normalizeDoc,
  toGridLayout,
  widgetItems,
} from './layout';

const doc = (items: AnyLayoutItem[], tabs: LayoutDoc['tabs'] = []): LayoutDoc => ({ tabs, items });

const items: LayoutItem[] = [
  { widget: 'w1', x: 0, y: 0, w: 6, h: 4 },
  {
    widget: 'w2',
    x: 6,
    y: 0,
    w: 6,
    h: 4,
    bindings: { country: { target: 'param', param: 'country_code' } },
  },
];

describe('toGridLayout', () => {
  it('maps widget ulids onto grid ids, geometry verbatim', () => {
    expect(toGridLayout(items)).toEqual([
      { i: 'w1', x: 0, y: 0, w: 6, h: 4 },
      { i: 'w2', x: 6, y: 0, w: 6, h: 4 },
    ]);
  });
});

describe('fromGridLayout', () => {
  it('round-trips and preserves bindings the grid never saw', () => {
    const moved = toGridLayout(items).map((g) => (g.i === 'w2' ? { ...g, x: 0, y: 4 } : g));
    const result = fromGridLayout(moved, items);
    expect(result).toEqual([
      { widget: 'w1', x: 0, y: 0, w: 6, h: 4 },
      {
        widget: 'w2',
        x: 0,
        y: 4,
        w: 6,
        h: 4,
        bindings: { country: { target: 'param', param: 'country_code' } },
      },
    ]);
  });
});

describe('appendWidget', () => {
  it('alternates left/right columns at the bottom of the grid', () => {
    let items: AnyLayoutItem[] = [];
    items = appendWidget(doc(items), 'a');
    items = appendWidget(doc(items), 'b');
    items = appendWidget(doc(items), 'c');
    expect(items).toEqual([
      { widget: 'a', x: 0, y: 0, w: 6, h: 4 },
      { widget: 'b', x: 6, y: 0, w: 6, h: 4 },
      { widget: 'c', x: 0, y: 4, w: 6, h: 4 },
    ]);
  });

  it('is a no-op (same reference) for a widget already in the layout', () => {
    const items = appendWidget(doc([]), 'a');
    expect(appendWidget(doc(items), 'a')).toBe(items);
  });

  it('tags the new item with the active tab and stacks per tab', () => {
    const base = doc(
      [{ widget: 'a', x: 0, y: 0, w: 6, h: 4, tabId: 't1' }],
      [
        { id: 't1', title: 'One' },
        { id: 't2', title: 'Two' },
      ],
    );
    // Tab two is empty, so its first tile starts at the top, not below tab one.
    expect(appendWidget(base, 'b', 't2').at(-1)).toEqual({
      widget: 'b',
      x: 0,
      y: 0,
      w: 6,
      h: 4,
      tabId: 't2',
    });
  });
});

describe('normalizeDoc', () => {
  it('reads the LEGACY bare item list as a tab-less document', () => {
    expect(normalizeDoc(items)).toEqual({ tabs: [], items });
  });

  it('reads the current document and tolerates junk', () => {
    const tabs = [{ id: 't1', title: 'One' }];
    expect(normalizeDoc({ tabs, items })).toEqual({ tabs, items });
    expect(normalizeDoc(null)).toEqual({ tabs: [], items: [] });
    expect(normalizeDoc(undefined)).toEqual({ tabs: [], items: [] });
  });
});

describe('itemsForTab', () => {
  const tabs = [
    { id: 't1', title: 'One' },
    { id: 't2', title: 'Two' },
  ];
  const tagged: AnyLayoutItem[] = [
    { widget: 'a', x: 0, y: 0, w: 6, h: 4, tabId: 't1' },
    { widget: 'b', x: 0, y: 0, w: 6, h: 4, tabId: 't2' },
    // Untagged (legacy) item — belongs to the FIRST tab, never nowhere.
    { widget: 'c', x: 6, y: 0, w: 6, h: 4 },
    // Points at a tab that no longer exists — also falls back to the first.
    { widget: 'd', x: 6, y: 4, w: 6, h: 4, tabId: 'gone' },
  ];

  it('a tab-less document shows everything', () => {
    expect(itemsForTab(doc(tagged), null)).toEqual(tagged);
  });

  it('untagged and orphaned items land on the first tab', () => {
    expect(itemsForTab(doc(tagged, tabs), 't1').map(itemKey)).toEqual(['a', 'c', 'd']);
    expect(itemsForTab(doc(tagged, tabs), 't2').map(itemKey)).toEqual(['b']);
  });
});

describe('mergeTabItems', () => {
  const tabs = [
    { id: 't1', title: 'One' },
    { id: 't2', title: 'Two' },
  ];
  const all: AnyLayoutItem[] = [
    { widget: 'a', x: 0, y: 0, w: 6, h: 4, tabId: 't1' },
    { widget: 'b', x: 0, y: 0, w: 6, h: 4, tabId: 't2' },
  ];

  it('only touches the edited tab, keeping document order', () => {
    const merged = mergeTabItems(doc(all, tabs), 't1', [
      { widget: 'a', x: 6, y: 2, w: 6, h: 4, tabId: 't1' },
    ]);
    expect(merged).toEqual([
      { widget: 'a', x: 6, y: 2, w: 6, h: 4, tabId: 't1' },
      { widget: 'b', x: 0, y: 0, w: 6, h: 4, tabId: 't2' },
    ]);
  });

  it('an item dropped from the edited tab is dropped from the document', () => {
    expect(mergeTabItems(doc(all, tabs), 't1', []).map(itemKey)).toEqual(['b']);
  });
});

describe('text items', () => {
  it('appendTextItem produces a full-width card with a unique id', () => {
    const [card] = appendTextItem(doc([]), 'heading', '## Hi') as TextItem[];
    expect(card.kind).toBe('text');
    expect(card.text).toBe('## Hi');
    expect(card.variant).toBe('heading');
    expect(card.w).toBe(12);
    expect(card.id).toMatch(/^txt-/);
  });

  it('a callout card defaults to the info tone; other variants carry none', () => {
    const [warn] = appendTextItem(doc([]), 'callout', 'alerta', null, {
      tone: 'warn',
    }) as TextItem[];
    expect(warn.tone).toBe('warn');

    const [plain] = appendTextItem(doc([]), 'callout', 'alerta') as TextItem[];
    expect(plain.tone).toBe('info');

    // tone is callout-only server-side — writing it elsewhere would just be
    // dropped on save and make the draft differ from what a reload returns.
    const [note] = appendTextItem(doc([]), 'text', 'nota', null, { tone: 'warn' }) as TextItem[];
    expect(note.tone).toBeUndefined();
  });

  it('keys as text:<id> and is excluded from widgetItems', () => {
    const items = appendTextItem(doc([{ widget: 'a', x: 0, y: 0, w: 6, h: 4 }]), 'text', 'note');
    const card = items.at(-1) as TextItem;
    expect(itemKey(card)).toBe(`text:${card.id}`);
    expect(widgetItems(doc(items)).map((i) => i.widget)).toEqual(['a']);
  });

  it('survives a grid round-trip with its content intact', () => {
    const items = appendTextItem(doc([]), 'text', '**bold**');
    const moved = toGridLayout(items).map((g) => ({ ...g, y: 9 }));
    expect(fromGridLayout(moved, items)).toEqual([{ ...items[0], y: 9 }]);
  });
});

describe('materializeTabs', () => {
  it('writes tab one down and pins every untagged item to it', () => {
    const result = materializeTabs(doc(items), 'Aba 1');
    expect(result.tabs).toHaveLength(1);
    expect(result.tabs[0].title).toBe('Aba 1');
    expect(result.items.every((item) => item.tabId === result.tabs[0].id)).toBe(true);
  });

  it('is a no-op once tabs exist', () => {
    const withTabs = doc(items, [{ id: 't1', title: 'One' }]);
    expect(materializeTabs(withTabs, 'Aba 1')).toBe(withTabs);
  });
});

it('says which cards the page of another system does not write', () => {
  const variants = [
    'text',
    'heading',
    'callout',
    'link',
    'image',
    'page',
    'sheet',
    'live',
    'action',
    'records',
  ];
  expect(variants.filter((variant) => isOfStudio({ variant } as TextItem))).toEqual([
    'image',
    'page',
    'sheet',
    'live',
    'action',
    'records',
  ]);
});
