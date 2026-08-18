// The responsive resolver is the ONE piece of geometry the studio, the embed
// iframe and the public link page share — a bug here does not break one
// channel, it breaks the promise that a published dashboard looks the same
// everywhere. Hence the paranoia below: both stored document shapes, empty
// tabs, single full-width cards, deliberately overlapping items.
import { describe, expect, it } from 'vitest';
import {
  BREAKPOINT_MIN_WIDTH,
  DESKTOP_COLUMNS,
  GRID_GAP,
  GRID_ROW_HEIGHT,
  MIN_ROWS_BLOCK,
  MIN_ROWS_TILE,
  blockClassFor,
  breakpointForWidth,
  columnsForBreakpoint,
  isPairable,
  minRowsFor,
  normalizeSource,
  reflowRows,
  reflowWidth,
  resolveItems,
  resolveLayoutDoc,
  resolvedTabItems,
  rowsToPx,
  scaleWidth,
  selectTabItems,
  type LayoutCardStyleLike,
  type LayoutGeometry,
} from './responsive';

interface Item extends LayoutGeometry {
  id: string;
}

const widget = (id: string, x: number, y: number, w: number, h: number, tabId?: string): Item => ({
  id,
  x,
  y,
  w,
  h,
  ...(tabId ? { tabId } : {}),
});

const styled = (
  id: string,
  x: number,
  y: number,
  w: number,
  h: number,
  style: LayoutCardStyleLike,
): Item => ({ id, x, y, w, h, style });

const text = (id: string, variant: 'text' | 'heading' | 'callout', y: number, h: number): Item => ({
  id,
  kind: 'text',
  variant,
  x: 0,
  y,
  w: 12,
  h,
});

/** Reading order of a resolved list, by item id. */
const order = (items: Array<{ item: Item }>) => items.map(({ item }) => item.id);

describe('breakpointForWidth', () => {
  it('maps the three device classes', () => {
    expect(breakpointForWidth(390)).toBe('sm');
    expect(breakpointForWidth(639)).toBe('sm');
    expect(breakpointForWidth(640)).toBe('md');
    expect(breakpointForWidth(768)).toBe('md');
    expect(breakpointForWidth(1023)).toBe('md');
    expect(breakpointForWidth(1024)).toBe('lg');
    expect(breakpointForWidth(1440)).toBe('lg');
  });

  it('treats an unmeasured width as desktop rather than collapsing the grid', () => {
    expect(breakpointForWidth(0)).toBe('lg');
    expect(breakpointForWidth(Number.NaN)).toBe('lg');
    expect(breakpointForWidth(-10)).toBe('lg');
  });

  it('exposes coherent column counts', () => {
    // sm is a stack of HALF-columns: an ordinary card spans both, a tile one.
    expect(columnsForBreakpoint('sm')).toBe(2);
    expect(columnsForBreakpoint('md')).toBe(2);
    expect(columnsForBreakpoint('lg')).toBe(DESKTOP_COLUMNS);
    expect(BREAKPOINT_MIN_WIDTH.sm).toBe(0);
  });
});

describe('scaleWidth', () => {
  it('collapses everything to one column on a single-column grid', () => {
    for (const w of [1, 3, 6, 8, 12]) expect(scaleWidth(w, 1)).toBe(1);
  });

  it('keeps relative widths on a tablet: half or less stays half', () => {
    expect(scaleWidth(1, 2)).toBe(1);
    expect(scaleWidth(3, 2)).toBe(1);
    expect(scaleWidth(6, 2)).toBe(1);
    expect(scaleWidth(8, 2)).toBe(1);
    expect(scaleWidth(9, 2)).toBe(2);
    expect(scaleWidth(12, 2)).toBe(2);
  });
});

describe('blockClassFor — how a card reacts to being widened', () => {
  it('reads a text card off its variant', () => {
    expect(blockClassFor(text('h', 'heading', 0, 1))).toBe('heading');
    expect(blockClassFor(text('t', 'text', 0, 2))).toBe('text');
    expect(blockClassFor(text('c', 'callout', 0, 2))).toBe('text');
  });

  it('calls a quarter-width, short card a tile', () => {
    expect(blockClassFor(widget('a', 0, 0, 3, 3))).toBe('tile');
    expect(blockClassFor(widget('a', 0, 0, 3, 2))).toBe('tile');
    expect(blockClassFor(widget('a', 0, 0, 1, 1))).toBe('tile');
  });

  it('calls a quarter-width, TALL card a stack — its height is item count', () => {
    // The showcase's boxed KPI column: four boxes, 3 wide and 5 tall.
    expect(blockClassFor(widget('a', 0, 0, 3, 5))).toBe('stack');
    expect(blockClassFor(widget('a', 0, 0, 2, 4))).toBe('stack');
  });

  it('calls anything wider than a quarter a content block', () => {
    expect(blockClassFor(widget('a', 0, 0, 4, 4))).toBe('block');
    expect(blockClassFor(widget('a', 0, 0, 12, 2))).toBe('block');
  });

  it('prefers the block type the placement style names over the aspect', () => {
    // card-style only lets these keys reach a trend…
    expect(blockClassFor(styled('a', 0, 0, 3, 5, { variant: 'kpi' }))).toBe('tile');
    expect(blockClassFor(styled('a', 0, 0, 3, 5, { spark: 'area' }))).toBe('tile');
    expect(blockClassFor(styled('a', 0, 0, 3, 5, { accent: 'var(--c-1)' }))).toBe('tile');
    // …and these only a kpis list.
    expect(blockClassFor(styled('a', 0, 0, 3, 2, { variant: 'boxed' }))).toBe('stack');
    expect(blockClassFor(styled('a', 0, 0, 3, 2, { columns: 1 }))).toBe('stack');
  });

  it('never lets a style hint promote a WIDE card to a tile', () => {
    // An accented full-width chart must not be compacted like a KPI.
    expect(blockClassFor(styled('a', 0, 0, 12, 4, { accent: 'var(--c-1)' }))).toBe('block');
  });
});

describe('minRowsFor', () => {
  it('gives a content-sized card room to stay legible', () => {
    expect(minRowsFor(widget('a', 0, 0, 6, 4))).toBe(MIN_ROWS_BLOCK);
    expect(minRowsFor(widget('a', 0, 0, 4, 1))).toBe(MIN_ROWS_BLOCK);
    expect(minRowsFor(widget('a', 0, 0, 12, 2))).toBe(MIN_ROWS_BLOCK);
  });

  it('keeps a quarter-width tile compact whatever its height', () => {
    expect(minRowsFor(widget('a', 0, 0, 3, 3))).toBe(MIN_ROWS_TILE);
    expect(minRowsFor(widget('a', 0, 0, 3, 2))).toBe(MIN_ROWS_TILE);
    expect(minRowsFor(widget('a', 0, 0, 2, 1))).toBe(MIN_ROWS_TILE);
  });

  it('leaves a heading card as the one-row section rule it is', () => {
    expect(minRowsFor(text('h', 'heading', 0, 1))).toBe(1);
    expect(minRowsFor(text('t', 'text', 0, 1))).toBe(2);
    expect(minRowsFor(text('c', 'callout', 0, 1))).toBe(2);
  });
});

describe('reflowWidth', () => {
  it('is the identity on the authored grid', () => {
    for (const w of [1, 3, 6, 12]) expect(reflowWidth(widget('a', 0, 0, w, 3), 'lg')).toBe(w);
  });

  it('scales onto two columns on a tablet', () => {
    expect(reflowWidth(widget('a', 0, 0, 3, 3), 'md')).toBe(1);
    expect(reflowWidth(widget('a', 0, 0, 6, 3), 'md')).toBe(1);
    expect(reflowWidth(widget('a', 0, 0, 12, 3), 'md')).toBe(2);
  });

  it('gives a phone tile one half-column and everything else the screen', () => {
    expect(reflowWidth(widget('a', 0, 0, 3, 3), 'sm')).toBe(1);
    expect(reflowWidth(widget('a', 0, 0, 4, 3), 'sm')).toBe(2);
    expect(reflowWidth(widget('a', 0, 0, 12, 3), 'sm')).toBe(2);
    // A text card is never half a card: a section heading spans the screen.
    expect(reflowWidth(text('h', 'heading', 0, 1), 'sm')).toBe(2);
  });
});

describe('reflowRows — the compaction rule', () => {
  it('never touches the authored height on a desktop', () => {
    for (const h of [1, 3, 5, 8]) expect(reflowRows(widget('a', 0, 0, 3, h), 'lg')).toBe(h);
  });

  it('compacts a KPI tile at every width it is widened to', () => {
    const kpi = widget('kpi', 0, 0, 3, 3);
    // 3/12 → 1/2 of a tablet: twice as wide, so 3 rows → 2 (156px).
    expect(reflowRows(kpi, 'md', 1)).toBe(2);
    // 3/12 → 1/2 of a phone (paired): same gain, same answer.
    expect(reflowRows(kpi, 'sm', 1)).toBe(2);
    // 3/12 → the whole phone (unpaired): four times as wide, floored at 2.
    expect(reflowRows(kpi, 'sm', 2)).toBe(2);
  });

  it('lands a compacted tile in the 150–200px band a KPI card needs', () => {
    const px = rowsToPx(reflowRows(widget('kpi', 0, 0, 3, 3), 'sm', 2));
    expect(px).toBeGreaterThanOrEqual(150);
    expect(px).toBeLessThanOrEqual(200);
  });

  it('compacts a taller tile proportionally before it hits the floor', () => {
    // A 6-row card at a quarter width, doubled in relative width → 3 rows.
    expect(reflowRows(styled('t', 0, 0, 3, 6, { variant: 'kpi' }), 'md', 1)).toBe(3);
    // …and quadrupled → 2 (the floor), not 1.
    expect(reflowRows(styled('t', 0, 0, 3, 6, { variant: 'kpi' }), 'sm', 2)).toBe(2);
  });

  it('never compacts a stack — four boxed KPIs still need four boxes', () => {
    const stack = widget('boxed', 0, 0, 3, 5);
    expect(reflowRows(stack, 'sm', 2)).toBe(5);
    expect(reflowRows(stack, 'md', 1)).toBe(5);
  });

  it('never compacts a chart or a table: width makes them better, not shorter', () => {
    expect(reflowRows(widget('chart', 0, 0, 8, 4), 'sm', 2)).toBe(4);
    expect(reflowRows(widget('table', 0, 0, 12, 5), 'md', 2)).toBe(5);
  });

  it('still raises a squashed content card to the legible floor', () => {
    expect(reflowRows(widget('short', 0, 0, 6, 1), 'sm', 2)).toBe(MIN_ROWS_BLOCK);
    expect(reflowRows(widget('short', 0, 0, 3, 1), 'sm', 2)).toBe(MIN_ROWS_TILE);
  });

  it('leaves a card that did not gain width alone', () => {
    // 8/12 → 1/2 of a tablet is NARROWER; there is nothing to give back.
    expect(reflowRows(widget('a', 0, 0, 8, 4), 'md', 1)).toBe(4);
  });
});

describe('resolveItems — lg is the identity', () => {
  it('returns the authored geometry untouched', () => {
    const items = [widget('a', 0, 0, 6, 4), widget('b', 6, 0, 6, 4), widget('c', 0, 4, 12, 3)];
    expect(resolveItems(items, 'lg')).toEqual([
      { item: items[0], x: 0, y: 0, w: 6, h: 4 },
      { item: items[1], x: 6, y: 0, w: 6, h: 4 },
      { item: items[2], x: 0, y: 4, w: 12, h: 3 },
    ]);
  });

  it('repairs a corrupt document instead of trusting it', () => {
    const broken = [{ id: 'x', x: -4, y: -2, w: 99, h: 0 } as Item];
    expect(resolveItems(broken, 'lg')).toEqual([{ item: broken[0], x: 0, y: 0, w: 12, h: 1 }]);
  });

  it('preserves deliberate overlaps on the desktop grid', () => {
    const items = [widget('a', 0, 0, 6, 4), widget('b', 3, 2, 6, 4)];
    const resolved = resolveItems(items, 'lg');
    expect(resolved[0]).toMatchObject({ x: 0, y: 0 });
    expect(resolved[1]).toMatchObject({ x: 3, y: 2 });
  });
});

describe('resolveItems — sm stacks in reading order', () => {
  const items = [
    widget('right', 6, 0, 6, 4),
    widget('left', 0, 0, 6, 4),
    widget('below', 0, 4, 12, 5),
  ];

  it('orders top row first, then left to right', () => {
    expect(order(resolveItems(items, 'sm'))).toEqual(['left', 'right', 'below']);
  });

  it('makes every non-tile card full width', () => {
    for (const cell of resolveItems(items, 'sm')) {
      expect(cell.x).toBe(0);
      expect(cell.w).toBe(2);
    }
  });

  it('stacks without gaps or overlaps', () => {
    const resolved = resolveItems(items, 'sm');
    let cursor = 0;
    for (const cell of resolved) {
      expect(cell.y).toBe(cursor);
      cursor += cell.h;
    }
  });

  it('raises a squashed content card to the legible floor and never shrinks a tall one', () => {
    const resolved = resolveItems([widget('short', 0, 0, 6, 1), widget('tall', 0, 3, 6, 8)], 'sm');
    expect(resolved[0].h).toBe(MIN_ROWS_BLOCK);
    expect(resolved[1].h).toBe(8);
  });

  it('keeps a heading card one row tall', () => {
    const resolved = resolveItems([text('h', 'heading', 0, 1), text('t', 'text', 1, 1)], 'sm');
    expect(resolved[0].h).toBe(1);
    expect(resolved[1].h).toBe(2);
  });
});

describe('resolveItems — sm pairs tiles two-up', () => {
  /** The showcase KPI row: four 3x3 trend cards. */
  const kpis = () => [0, 3, 6, 9].map((x, i) => widget(`k${i}`, x, 0, 3, 3));

  it('puts two KPI cards on one row and compacts both', () => {
    const resolved = resolveItems(kpis(), 'sm');
    expect(resolved.map((c) => [c.item.id, c.x, c.y, c.w, c.h])).toEqual([
      ['k0', 0, 0, 1, 2],
      ['k1', 1, 0, 1, 2],
      ['k2', 0, 2, 1, 2],
      ['k3', 1, 2, 1, 2],
    ]);
  });

  it('halves the scroll a KPI row costs', () => {
    const before = kpis().reduce((sum, k) => sum + rowsToPx(k.h) + GRID_GAP, 0);
    const rows = resolveItems(kpis(), 'sm');
    const after = rowsToPx(rows[0].h) * 2 + GRID_GAP * 2;
    expect(after).toBeLessThan(before / 2);
  });

  it('does NOT pair a tile whose neighbour is wide', () => {
    const items = [
      widget('kpi', 0, 0, 3, 3),
      widget('chart', 3, 0, 9, 4),
      widget('kpi2', 0, 4, 3, 3),
    ];
    const resolved = resolveItems(items, 'sm');
    // Each takes the full width; nothing jumps ahead of the chart to pair.
    expect(resolved.map((c) => [c.item.id, c.x, c.y, c.w])).toEqual([
      ['kpi', 0, 0, 2],
      ['chart', 0, 2, 2],
      ['kpi2', 0, 6, 2],
    ]);
  });

  it('widens the odd tile out rather than leaving a hole', () => {
    const items = [0, 3, 6].map((x, i) => widget(`k${i}`, x, 0, 3, 3));
    const resolved = resolveItems(items, 'sm');
    expect(resolved.map((c) => [c.item.id, c.x, c.y, c.w])).toEqual([
      ['k0', 0, 0, 1],
      ['k1', 1, 0, 1],
      ['k2', 0, 2, 2],
    ]);
  });

  it('never pairs a text card, whatever its width', () => {
    const items = [text('h', 'heading', 0, 1), text('t', 'text', 1, 2)];
    for (const cell of resolveItems(items, 'sm')) expect(cell.w).toBe(2);
    expect(isPairable(text('h', 'heading', 0, 1))).toBe(false);
  });

  it('lets a pair of unequal heights keep its own heights', () => {
    // A tile (compacts to 2) beside a stack (keeps its 5).
    const items = [widget('tile', 0, 0, 3, 3), widget('stack', 3, 0, 3, 5)];
    const resolved = resolveItems(items, 'sm');
    expect(resolved.map((c) => [c.item.id, c.x, c.y, c.h])).toEqual([
      ['tile', 0, 0, 2],
      ['stack', 1, 0, 5],
    ]);
  });

  it('never places a card above one that reads before it', () => {
    const items = [
      widget('a', 0, 0, 3, 3),
      widget('wide', 0, 3, 12, 4),
      widget('b', 0, 7, 3, 3),
      widget('c', 3, 7, 3, 3),
    ];
    const resolved = resolveItems(items, 'sm');
    const byId = Object.fromEntries(resolved.map((c) => [c.item.id, c]));
    expect(byId.a.y).toBeLessThan(byId.wide.y);
    expect(byId.wide.y).toBeLessThan(byId.b.y);
    expect(byId.b.y).toBe(byId.c.y);
    expect(order(resolved)).toEqual(['a', 'wide', 'b', 'c']);
  });

  it('is deterministic for overlapping tiles', () => {
    const items = [widget('a', 0, 0, 3, 3), widget('b', 0, 0, 3, 3), widget('c', 0, 0, 3, 3)];
    expect(order(resolveItems(items, 'sm'))).toEqual(['a', 'b', 'c']);
    expect(order(resolveItems(items, 'sm'))).toEqual(order(resolveItems(items, 'sm')));
  });
});

describe('resolveItems — md keeps relative widths in two columns', () => {
  it('pairs two half-width cards side by side', () => {
    const items = [widget('a', 0, 0, 6, 4), widget('b', 6, 0, 6, 4)];
    const resolved = resolveItems(items, 'md');
    expect(resolved.map((c) => [c.item.id, c.x, c.y, c.w])).toEqual([
      ['a', 0, 0, 1],
      ['b', 1, 0, 1],
    ]);
  });

  it('gives a full-width card the whole row, below its predecessors', () => {
    const items = [widget('a', 0, 0, 6, 4), widget('b', 6, 0, 6, 4), widget('wide', 0, 4, 12, 3)];
    const resolved = resolveItems(items, 'md');
    const wide = resolved.find((c) => c.item.id === 'wide')!;
    expect(wide).toMatchObject({ x: 0, w: 2, y: 4 });
  });

  it('flows a row of four KPI tiles into a 2x2 block', () => {
    const items = [
      widget('k1', 0, 0, 3, 2),
      widget('k2', 3, 0, 3, 2),
      widget('k3', 6, 0, 3, 2),
      widget('k4', 9, 0, 3, 2),
    ];
    expect(resolveItems(items, 'md').map((c) => [c.item.id, c.x, c.y])).toEqual([
      ['k1', 0, 0],
      ['k2', 1, 0],
      ['k3', 0, 2],
      ['k4', 1, 2],
    ]);
  });

  it('never places a card above one that reads before it', () => {
    const items = [widget('wide', 0, 0, 12, 4), widget('a', 0, 4, 6, 4), widget('b', 6, 4, 6, 4)];
    const resolved = resolveItems(items, 'md');
    const byId = Object.fromEntries(resolved.map((c) => [c.item.id, c]));
    expect(byId.wide.y).toBe(0);
    expect(byId.a.y).toBe(4);
    expect(byId.b.y).toBe(4);
  });

  it('resolves overlapping items to a deterministic, non-overlapping flow', () => {
    const items = [widget('a', 0, 0, 6, 4), widget('b', 0, 0, 6, 4), widget('c', 0, 0, 6, 4)];
    const resolved = resolveItems(items, 'md');
    expect(order(resolved)).toEqual(['a', 'b', 'c']);
    expect(resolved.map((c) => [c.x, c.y])).toEqual([
      [0, 0],
      [1, 0],
      [0, 4],
    ]);
  });
});

describe('resolveItems — degenerate inputs', () => {
  it('returns nothing for an empty list at every breakpoint', () => {
    for (const bp of ['sm', 'md', 'lg'] as const) expect(resolveItems([], bp)).toEqual([]);
  });

  it('places a single full-width card at the origin at every breakpoint', () => {
    const only = [widget('only', 0, 0, 12, 4)];
    expect(resolveItems(only, 'lg')[0]).toMatchObject({ x: 0, y: 0, w: 12, h: 4 });
    expect(resolveItems(only, 'md')[0]).toMatchObject({ x: 0, y: 0, w: 2, h: 4 });
    expect(resolveItems(only, 'sm')[0]).toMatchObject({ x: 0, y: 0, w: 2, h: 4 });
  });

  it('places a lone tile full width', () => {
    expect(resolveItems([widget('kpi', 0, 0, 3, 3)], 'sm')[0]).toMatchObject({ x: 0, w: 2, h: 2 });
  });
});

describe('normalizeSource / selectTabItems', () => {
  it('reads a LEGACY bare item list as one implicit tab', () => {
    const items = [widget('a', 0, 0, 6, 4)];
    expect(normalizeSource(items)).toEqual({ tabs: [], items });
    expect(selectTabItems([], items, null)).toEqual(items);
  });

  it('survives null, undefined and junk', () => {
    expect(normalizeSource(null)).toEqual({ tabs: [], items: [] });
    expect(normalizeSource(undefined)).toEqual({ tabs: [], items: [] });
    expect(normalizeSource({} as never)).toEqual({ tabs: [], items: [] });
  });

  it('falls back to the first tab for untagged and orphaned items', () => {
    const tabs = [{ id: 'one' }, { id: 'two' }];
    const items = [
      widget('untagged', 0, 0, 6, 4),
      widget('orphan', 0, 0, 6, 4, 'deleted-tab'),
      widget('second', 0, 0, 6, 4, 'two'),
    ];
    expect(selectTabItems(tabs, items, 'one').map((i) => i.id)).toEqual(['untagged', 'orphan']);
    expect(selectTabItems(tabs, items, 'two').map((i) => i.id)).toEqual(['second']);
  });
});

describe('resolveLayoutDoc', () => {
  const doc = {
    tabs: [
      { id: 'ov', title: 'Overview' },
      { id: 'det', title: 'Detail' },
    ],
    items: [
      widget('a', 0, 0, 6, 4, 'ov'),
      widget('b', 6, 0, 6, 4, 'ov'),
      widget('c', 0, 0, 12, 4, 'det'),
    ],
  };

  it('resolves every tab, in document order', () => {
    const resolved = resolveLayoutDoc(doc, 390);
    expect(resolved.breakpoint).toBe('sm');
    expect(resolved.columns).toBe(2);
    expect(resolved.tabs.map((tab) => tab.id)).toEqual(['ov', 'det']);
    expect(order(resolved.tabs[0].items)).toEqual(['a', 'b']);
    expect(order(resolved.tabs[1].items)).toEqual(['c']);
  });

  it('keeps the tab descriptor so a caller can still draw the tab bar', () => {
    expect(resolveLayoutDoc(doc, 1440).tabs[0].tab).toEqual(doc.tabs[0]);
  });

  it('exposes an empty tab as an empty cell list, not a missing tab', () => {
    const resolved = resolveLayoutDoc(
      { tabs: [{ id: 'ov' }, { id: 'empty' }], items: [widget('a', 0, 0, 6, 4, 'ov')] },
      390,
    );
    expect(resolved.tabs).toHaveLength(2);
    expect(resolved.tabs[1].items).toEqual([]);
    expect(resolvedTabItems(resolved, 'empty')).toEqual([]);
  });

  it('reads a LEGACY bare array as one nameless tab', () => {
    const resolved = resolveLayoutDoc([widget('a', 0, 0, 6, 4), widget('b', 6, 0, 6, 4)], 390);
    expect(resolved.tabs).toHaveLength(1);
    expect(resolved.tabs[0].tab).toBeNull();
    expect(resolved.tabs[0].id).toBeNull();
    expect(order(resolvedTabItems(resolved, null))).toEqual(['a', 'b']);
  });

  it('pairs and compacts the tiles of a LEGACY bare array too', () => {
    const legacy = [0, 3, 6, 9].map((x, i) => widget(`k${i}`, x, 0, 3, 3));
    const cells = resolvedTabItems(resolveLayoutDoc(legacy, 390), null);
    expect(cells.map((c) => [c.item.id, c.x, c.y, c.w, c.h])).toEqual([
      ['k0', 0, 0, 1, 2],
      ['k1', 1, 0, 1, 2],
      ['k2', 0, 2, 1, 2],
      ['k3', 1, 2, 1, 2],
    ]);
  });

  it('always exposes at least one tab, even for an empty document', () => {
    const resolved = resolveLayoutDoc({ tabs: [], items: [] }, 390);
    expect(resolved.tabs).toHaveLength(1);
    expect(resolved.tabs[0].items).toEqual([]);
  });

  it('falls back to the first tab when the requested one is unknown', () => {
    const resolved = resolveLayoutDoc(doc, 1440);
    expect(order(resolvedTabItems(resolved, 'gone'))).toEqual(['a', 'b']);
  });

  it('produces the SAME geometry a desktop studio draws', () => {
    const resolved = resolveLayoutDoc(doc, 1440);
    expect(resolved.columns).toBe(12);
    expect(resolvedTabItems(resolved, 'ov')).toEqual([
      { item: doc.items[0], x: 0, y: 0, w: 6, h: 4 },
      { item: doc.items[1], x: 6, y: 0, w: 6, h: 4 },
    ]);
  });
});

describe('the showcase dashboard on a phone', () => {
  // "Visão Executiva" tab 1, verbatim: a 4-tile KPI row, a callout, a section
  // heading, the stages ladder + boxed KPI column + grouped table, another
  // heading, then the area chart and the donut. This is the layout the
  // compaction rule exists for.
  const tab1: Item[] = [
    ...[0, 3, 6, 9].map((x, i) => widget(`kpi${i}`, x, 0, 3, 3)),
    text('callout', 'callout', 3, 2),
    text('head1', 'heading', 5, 1),
    widget('stages', 0, 6, 5, 5),
    widget('boxed', 5, 6, 3, 5),
    widget('table', 8, 6, 4, 5),
    text('head2', 'heading', 11, 1),
    widget('area', 0, 12, 8, 4),
    widget('donut', 8, 12, 4, 4),
  ];

  /** Pixel offset of the top of a cell, mirroring the CSS grid arithmetic. */
  const topPx = (y: number) => y * (GRID_ROW_HEIGHT + GRID_GAP);

  it('costs 4 rows for the KPI row where it used to cost 12', () => {
    const resolved = resolveItems(tab1, 'sm');
    const kpis = resolved.filter((c) => c.item.id.startsWith('kpi'));
    // Before: four full-width cards at their authored 3 rows each = 12.
    // After: two paired rows of compacted 2-row cards = 4.
    expect(Math.max(...kpis.map((c) => c.y + c.h))).toBe(4);
    for (const cell of kpis) expect(rowsToPx(cell.h)).toBeLessThanOrEqual(200);
  });

  it('reaches the first visualization in less than half the scroll', () => {
    const resolved = resolveItems(tab1, 'sm');
    const stages = resolved.find((c) => c.item.id === 'stages')!;
    // Before: 12 rows of KPIs + callout 2 + heading 1 = 15 rows above it.
    expect(stages.y).toBeLessThan(15 / 2);
    expect(topPx(stages.y)).toBeLessThan(topPx(15) / 2);
  });

  it('shortens the whole tab by a quarter without dropping a card', () => {
    const resolved = resolveItems(tab1, 'sm');
    expect(resolved).toHaveLength(tab1.length);
    // One card per row at the authored heights would be 39 rows; only the KPI
    // row compacts, because everything else needs the height it was given.
    const stacked = tab1.reduce((sum, item) => sum + Math.max(item.h, minRowsFor(item)), 0);
    expect(stacked).toBe(39);
    const bottom = Math.max(...resolved.map((c) => c.y + c.h));
    expect(bottom).toBe(31);
  });

  it('keeps the story in the order its author told it', () => {
    expect(order(resolveItems(tab1, 'sm'))).toEqual([
      'kpi0',
      'kpi1',
      'kpi2',
      'kpi3',
      'callout',
      'head1',
      'stages',
      'boxed',
      'table',
      'head2',
      'area',
      'donut',
    ]);
  });

  it('leaves the desktop rendering byte-identical to the document', () => {
    for (const cell of resolveItems(tab1, 'lg')) {
      expect([cell.x, cell.y, cell.w, cell.h]).toEqual([
        cell.item.x,
        cell.item.y,
        cell.item.w,
        cell.item.h,
      ]);
    }
  });
});

describe('rowsToPx', () => {
  it('mirrors react-grid-layout arithmetic', () => {
    expect(rowsToPx(1)).toBe(GRID_ROW_HEIGHT);
    expect(rowsToPx(4)).toBe(4 * GRID_ROW_HEIGHT + 3 * GRID_GAP);
  });
});

describe('a full-width section heading never keeps desktop height', () => {
  // The bug this pins: a heading authored across all 12 columns gains no
  // WIDTH when it reflows (12/12 → 2/2), so the width-ratio compaction could
  // not see it and it kept whatever height its author drew — up to 240px of
  // blank space between a callout and the next section on a phone.
  for (const authored of [1, 2, 3, 4]) {
    it(`compacts an h=${authored} heading to one row below lg`, () => {
      const heading = text('h', 'heading', 0, authored);
      expect(reflowRows(heading, 'sm')).toBe(1);
      expect(reflowRows(heading, 'md')).toBe(1);
      // …and the desktop document is untouched.
      expect(reflowRows(heading, 'lg')).toBe(authored);
    });
  }

  it('removes the dead space between the card above it and the next section', () => {
    const doc: Item[] = [
      text('callout', 'callout', 0, 2),
      text('head', 'heading', 2, 3),
      widget('chart', 0, 5, 12, 4),
    ];
    const resolved = resolveItems(doc, 'sm');
    const head = resolved.find((c) => c.item.id === 'head')!;
    const chart = resolved.find((c) => c.item.id === 'chart')!;

    expect(head.h).toBe(1);
    // The section title now sits one row under the callout, and the chart
    // starts one row under the title — no 240px hole in between.
    expect(chart.y - head.y).toBe(1);
    expect(rowsToPx(chart.y - head.y)).toBe(GRID_ROW_HEIGHT);
  });

  it('still refuses to shrink a text or callout card, which really does wrap', () => {
    expect(reflowRows(text('t', 'text', 0, 4), 'sm')).toBe(4);
    expect(reflowRows(text('c', 'callout', 0, 3), 'sm')).toBe(3);
  });

  it('leaves a wide content block alone', () => {
    expect(reflowRows(widget('chart', 0, 0, 12, 5), 'sm')).toBe(5);
  });
});
