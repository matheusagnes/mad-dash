/**
 * Responsive dashboard geometry — the ONE place the studio, the embed iframe
 * and the public `/p/{token}` page agree on where a card lands.
 *
 * A dashboard document is authored on a 12-column desktop grid. On a phone
 * that grid is unreadable (a 3-column KPI tile is ~90px wide), so below the
 * desktop breakpoint the document is *re-flowed*, never merely squeezed:
 *
 *   lg  (>= 1024px)  12 columns — the authored geometry, untouched.
 *   md  (>=  640px)   2 columns — cards keep their relative width where it
 *                                 fits: half-or-narrower stays a half, wider
 *                                 becomes full width.
 *   sm  (<   640px)   2 half-columns — a full-width stack, EXCEPT that tiles
 *                                 (a quarter of the grid or less) pair up
 *                                 two-per-row: two 190px KPI cards read fine
 *                                 and halve the scroll.
 *
 * Reflow rules, in order:
 *   1. reading order = the document order a human perceives: top row first,
 *      left to right, ties broken by the item's position in the document
 *      (so overlapping items still resolve deterministically);
 *   2. WIDTH scales onto the target column count (see `reflowWidth`);
 *   3. HEIGHT is *compacted*, not merely floored (see `reflowRows`): a card
 *      that got proportionally wider gives back the rows that width bought
 *      it — but only if its content height is fixed. See BlockClass below;
 *   4. items are packed so they NEVER reorder — a card may sit beside its
 *      predecessor, never above it. Reading order is the contract.
 *
 * Pure, dependency-free and framework-free on purpose: `src/shared` feeds
 * every Vite entry, so this module must stay importable from the embed
 * (Tailwind-free, studio-free — see scripts/check-shared-css.mjs).
 */

/** Columns a dashboard document is authored against. */
/** The widest that a dashboard of fixed width gets, in pixels. */
export const PAGE_WIDTH = 1152;

export const DESKTOP_COLUMNS = 12;

/** Row height and gutter, in px — the arithmetic every channel mirrors. */
export const GRID_ROW_HEIGHT = 72;
export const GRID_GAP = 12;

export type LayoutBreakpoint = 'sm' | 'md' | 'lg';

/** Inclusive lower bound of each breakpoint, in CSS px. */
export const BREAKPOINT_MIN_WIDTH: Record<LayoutBreakpoint, number> = {
  sm: 0,
  md: 640,
  lg: 1024,
};

/**
 * Columns rendered at each breakpoint.
 *
 * `sm` is 2 rather than 1 because the phone grid is a one-column *stack of
 * half-columns*: ordinary cards span both, tiles span one and pair up.
 */
export const BREAKPOINT_COLUMNS: Record<LayoutBreakpoint, number> = {
  sm: 2,
  md: 2,
  lg: DESKTOP_COLUMNS,
};

/**
 * How a card's HEIGHT reacts to being widened — the only question the
 * resolver has to answer to compact a reflowed dashboard.
 *
 *   'heading'  a section rule: one line of text, at any width.
 *   'text'     a markdown note / callout: wraps, so extra width buys rows.
 *   'tile'     a single-value card — a `trend` (title + value + delta +
 *              optional sparkline) or a one-line `kpis`. Its content height
 *              is FIXED: ~14px title + ~30px value + ~14px caption + ~34px
 *              spark + padding ≈ 120px, whatever the width. Anything the
 *              author gave it beyond that was there to fill a desktop row,
 *              and is dead space once the card spans the screen.
 *   'stack'    a narrow card whose height is proportional to its ITEM COUNT —
 *              a boxed `kpis` column, a `list`, a `timeline`. Widening frees
 *              nothing: four boxed KPIs still need four boxes.
 *   'block'    a chart, a `table`, a `pivot`, a `stages` ladder. Height is
 *              the plot/rows area; widening makes it better, not shorter.
 *
 * Only 'heading', 'text' and 'tile' compact. The rest keep the height their
 * author measured, floored so a squashed card stays legible.
 */
export type BlockClass = 'heading' | 'text' | 'tile' | 'stack' | 'block';

/**
 * A card no wider than this (of 12) is a tile candidate — a quarter of the
 * grid is ~285px on a 1200px canvas, which fits one number and nothing else.
 */
export const TILE_MAX_COLS = 3;

/**
 * …and no taller than this. A single-value card is never authored taller
 * than three rows (240px); a narrow card that IS taller is carrying a stack
 * of items, whose height does not shrink when the card widens.
 */
export const TILE_MAX_ROWS = 3;

/**
 * Height floor (and, for a compacting class, the compaction target) in grid
 * rows. `rowsToPx` turns these into the pixel budgets quoted above:
 * 1 row = 72px, 2 = 156px, 3 = 240px.
 */
export const MIN_ROWS_HEADING = 1;
export const MIN_ROWS_TEXT = 2;
export const MIN_ROWS_TILE = 2;
export const MIN_ROWS_BLOCK = 3;

export const MIN_ROWS: Record<BlockClass, number> = {
  heading: MIN_ROWS_HEADING,
  text: MIN_ROWS_TEXT,
  tile: MIN_ROWS_TILE,
  stack: MIN_ROWS_BLOCK,
  block: MIN_ROWS_BLOCK,
};

/** Classes whose content height is fixed, so widening frees rows. */
const COMPACTS: Record<BlockClass, boolean> = {
  heading: true,
  text: false,
  tile: true,
  stack: false,
  block: false,
};

/**
 * Classes whose content height does not depend on the width AT ALL.
 *
 * A section rule is one line of text whether it spans three columns or the
 * whole screen, so its reflowed height is its floor — independently of how
 * much wider the reflow made it. That last part matters: the width-ratio rule
 * in `reflowRows` can only give rows back to a card that got *proportionally*
 * wider, and a heading authored at the full 12 columns does not (its gain is
 * exactly 1). Such a heading used to keep whatever height its author gave it
 * on the desktop grid — up to 240px of blank space above the next section on
 * a phone, which is precisely the space a section rule is not entitled to.
 *
 * A `tile` is deliberately NOT here: its content is fixed too, but a tile is
 * narrow by definition (see TILE_MAX_COLS), so it always widens and the ratio
 * rule already handles it — and clamping every tile straight to the floor
 * would throw away a taller card the author sized on purpose.
 */
const WIDTH_INDEPENDENT: Record<BlockClass, boolean> = {
  heading: true,
  text: false,
  tile: false,
  stack: false,
  block: false,
};

/**
 * Per-placement presentation override, as far as THIS module cares. It is the
 * only block-type evidence a layout document carries: `shared/blocks/
 * card-style` only lets `spark`/`accent` reach a `trend` and `columns` reach
 * a `kpis`, so their presence names the block behind a narrow card. Declared
 * structurally (not imported) to keep the module dependency-free.
 */
export interface LayoutCardStyleLike {
  variant?: string;
  spark?: string;
  accent?: string;
  columns?: number;
}

/**
 * The shape this module needs from a layout item. Deliberately structural:
 * the studio (`AnyLayoutItem`), the embed (`EmbedAnyItem`) and the public page
 * (`PublicAnyItem`) all satisfy it without sharing a type.
 */
export interface LayoutGeometry {
  x: number;
  y: number;
  w: number;
  h: number;
  /** Tab this item belongs to; absent = the first (or implicit) tab. */
  tabId?: string;
  /** 'text' for a markdown card, 'widget'/absent for a widget cell. */
  kind?: string;
  /** Text cards only — a heading is a section rule, not a content block. */
  variant?: string;
  /** Widget cells only — the placement's presentation override. */
  style?: LayoutCardStyleLike;
}

/** The minimum a tab descriptor must expose here. */
export interface LayoutTabLike {
  id: string;
}

/** A layout document, in either stored shape (legacy = a bare item list). */
export interface LayoutDocLike<I, T> {
  tabs?: T[];
  items?: I[];
  /** A document is one column of text and cards, at every width. */
  form?: 'document';
}

export type LayoutSourceLike<I, T> = LayoutDocLike<I, T> | I[] | null | undefined;

/** One item and where it actually lands at the resolved breakpoint. */
export interface ResolvedItem<I> {
  item: I;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface ResolvedTab<I, T> {
  /** The tab descriptor, or null for the implicit single tab. */
  tab: T | null;
  /** null for the implicit single tab. */
  id: string | null;
  items: ResolvedItem<I>[];
}

export interface ResolvedLayout<I, T> {
  breakpoint: LayoutBreakpoint;
  columns: number;
  /** Tabs in document order; always at least one entry. */
  tabs: ResolvedTab<I, T>[];
  isDocument: boolean;
}

/** Which breakpoint a viewport (or container) width falls into. */
export function breakpointForWidth(width: number): LayoutBreakpoint {
  if (!Number.isFinite(width) || width <= 0) return 'lg';
  if (width >= BREAKPOINT_MIN_WIDTH.lg) return 'lg';
  if (width >= BREAKPOINT_MIN_WIDTH.md) return 'md';
  return 'sm';
}

export function columnsForBreakpoint(breakpoint: LayoutBreakpoint): number {
  return BREAKPOINT_COLUMNS[breakpoint];
}

function intOr(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? Math.round(value) : fallback;
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

function isTextItem(item: LayoutGeometry): boolean {
  return item.kind === 'text';
}

/** Authored geometry, defended against a hand-edited or truncated document. */
function sanitize(item: LayoutGeometry): { x: number; y: number; w: number; h: number } {
  const w = clamp(intOr(item.w, 1), 1, DESKTOP_COLUMNS);
  return {
    w,
    h: Math.max(1, intOr(item.h, 1)),
    x: clamp(intOr(item.x, 0), 0, DESKTOP_COLUMNS - w),
    y: Math.max(0, intOr(item.y, 0)),
  };
}

/**
 * Which block a NARROW card holds, read off its placement override.
 * `undefined` when the document says nothing — the caller then falls back to
 * the authored aspect (see `blockClassFor`).
 */
function narrowClassFromStyle(style: LayoutCardStyleLike | undefined): BlockClass | undefined {
  if (!style) return undefined;
  // kpis: an explicit column count, or the boxed list variant.
  if (style.columns !== undefined || style.variant === 'boxed') return 'stack';
  // trend: the executive card variant, a sparkline shape, or an accent —
  // none of which any other block type accepts.
  if (style.variant === 'kpi' || style.spark !== undefined || style.accent !== undefined) {
    return 'tile';
  }
  return undefined;
}

/**
 * How the card's height should behave when it is reflowed.
 *
 * Pure and total — the layout document is the only input, so all three
 * channels classify a card identically and BEFORE its render request returns
 * (a class derived from the fetched block would make cards jump on load).
 */
export function blockClassFor(item: LayoutGeometry): BlockClass {
  if (isTextItem(item)) return item.variant === 'heading' ? 'heading' : 'text';

  const { w, h } = sanitize(item);
  // A card wider than a quarter of the grid is a content block: charts,
  // tables and pivots all live there, and none of them shrink when widened.
  if (w > TILE_MAX_COLS) return 'block';

  return narrowClassFromStyle(item.style) ?? (h <= TILE_MAX_ROWS ? 'tile' : 'stack');
}

/** Height floor for a reflowed card, in grid rows. */
export function minRowsFor(item: LayoutGeometry): number {
  return MIN_ROWS[blockClassFor(item)];
}

/** Authored width scaled onto `columns`, never narrower than one column. */
export function scaleWidth(w: number, columns: number): number {
  return clamp(Math.round((w / DESKTOP_COLUMNS) * columns), 1, columns);
}

/**
 * A card small enough to sit two-up on a phone: a quarter of the authored
 * grid or less, and not a text card (a note or a section heading spans the
 * screen — half a heading is not a heading).
 */
export function isPairable(item: LayoutGeometry): boolean {
  return !isTextItem(item) && sanitize(item).w <= TILE_MAX_COLS;
}

/** Columns the card spans at `breakpoint`, in that breakpoint's grid. */
export function reflowWidth(item: LayoutGeometry, breakpoint: LayoutBreakpoint): number {
  const { w } = sanitize(item);
  if (breakpoint === 'lg') return w;
  if (breakpoint === 'md') return scaleWidth(w, BREAKPOINT_COLUMNS.md);
  // sm: a tile keeps one half-column so it can pair; everything else spans
  // the screen. A tile that finds no partner is widened by the packer.
  return isPairable(item) ? 1 : BREAKPOINT_COLUMNS.sm;
}

/**
 * How much wider (relative to its container) the card became. 1 = unchanged,
 * 4 = a quarter-width card that now spans the screen.
 */
function widthGain(item: LayoutGeometry, breakpoint: LayoutBreakpoint, spanned: number): number {
  const authored = sanitize(item).w / DESKTOP_COLUMNS;
  const reflowed = spanned / BREAKPOINT_COLUMNS[breakpoint];
  return reflowed / authored;
}

/**
 * Rows the card spans at `breakpoint` — the compaction rule.
 *
 * `lg` is the authored height, always. Below it:
 *
 *   • a class whose content height is FIXED ('tile', 'heading') gives back
 *     the rows the extra width bought it: a 3×3 KPI card that now spans the
 *     whole phone is four times wider, so `3 / 4 → 1`, clamped up to the
 *     class floor → 2 rows / 156px. Never below the floor, never above the
 *     authored height (compaction only ever removes space);
 *   • every other class keeps its authored height, raised to the floor so a
 *     chart squeezed to one column is still tall enough to read.
 *
 * `spanned` is the width the card actually got — the packer may widen a
 * lone tile, and a card that did not widen must not be compacted.
 */
export function reflowRows(
  item: LayoutGeometry,
  breakpoint: LayoutBreakpoint,
  spanned: number = reflowWidth(item, breakpoint),
): number {
  const { h } = sanitize(item);
  if (breakpoint === 'lg') return h;

  const cls = blockClassFor(item);
  const floor = MIN_ROWS[cls];
  if (!COMPACTS[cls]) return Math.max(h, floor);

  // A class whose content height never depends on the width compacts to its
  // floor below `lg`, widened or not — a full-width section heading gains no
  // width and would otherwise keep the whole desktop height it was drawn at.
  if (WIDTH_INDEPENDENT[cls]) return Math.min(floor, Math.max(h, floor));

  const gain = widthGain(item, breakpoint, spanned);
  if (!Number.isFinite(gain) || gain <= 1) return Math.max(h, floor);

  // Floor and ceiling both apply: compaction may not push a card below what
  // its content needs, nor above the height its author already chose.
  return clamp(Math.round(h / gain), floor, Math.max(h, floor));
}

/**
 * Reading order: the row a human reads first, then left to right, then the
 * position in the document. The last tie-break is what makes overlapping
 * items (two cards sharing x and y — a legal, if ugly, document) resolve to a
 * stable order instead of whatever the sort implementation feels like.
 */
function readingOrder<I extends LayoutGeometry>(items: I[]): I[] {
  return items
    .map((item, index) => ({ item, index, geom: sanitize(item) }))
    .sort((a, b) => a.geom.y - b.geom.y || a.geom.x - b.geom.x || a.index - b.index)
    .map(({ item }) => item);
}

/**
 * Phone packing: a straight stack of full-width cards, except that two
 * CONSECUTIVE tiles share a row.
 *
 * Pairing is strictly local — a tile pairs with the item that reads right
 * after it or with nobody — which is what keeps the reading order intact: a
 * card can never jump ahead of a wide neighbour to find a partner. A tile
 * left without a partner takes the full width rather than leaving a hole.
 */
function packPhone<I extends LayoutGeometry>(ordered: I[]): ResolvedItem<I>[] {
  const columns = BREAKPOINT_COLUMNS.sm;
  const placed: ResolvedItem<I>[] = [];
  let y = 0;

  for (let i = 0; i < ordered.length; i += 1) {
    const left = ordered[i];
    const right = ordered[i + 1];

    if (isPairable(left) && right !== undefined && isPairable(right)) {
      const hl = reflowRows(left, 'sm', 1);
      const hr = reflowRows(right, 'sm', 1);
      placed.push({ item: left, x: 0, y, w: 1, h: hl });
      placed.push({ item: right, x: 1, y, w: 1, h: hr });
      y += Math.max(hl, hr);
      i += 1;
      continue;
    }

    const h = reflowRows(left, 'sm', columns);
    placed.push({ item: left, x: 0, y, w: columns, h });
    y += h;
  }

  return placed;
}

/**
 * Tablet packing: a skyline first-fit that never reorders. A card may sit
 * beside its predecessor, never above it — a hole in the grid is cheaper than
 * a reordered story.
 */
function packSkyline<I extends LayoutGeometry>(ordered: I[], columns: number): ResolvedItem<I>[] {
  const skyline = new Array<number>(columns).fill(0);
  const placed: ResolvedItem<I>[] = [];

  for (const item of ordered) {
    const w = reflowWidth(item, 'md');
    const h = reflowRows(item, 'md', w);

    let bestX = 0;
    let bestY = Number.POSITIVE_INFINITY;
    for (let x = 0; x <= columns - w; x += 1) {
      let y = 0;
      for (let c = x; c < x + w; c += 1) y = Math.max(y, skyline[c]);
      if (y < bestY) {
        bestY = y;
        bestX = x;
      }
    }

    for (let c = bestX; c < bestX + w; c += 1) skyline[c] = bestY + h;
    placed.push({ item, x: bestX, y: bestY, w, h });
  }

  return placed;
}

/**
 * Places one tab's items at `breakpoint`.
 *
 * `lg` is the identity (sanitized) geometry — a published dashboard must look
 * on a desktop exactly like the document says, overlaps and holes included.
 * Below it, items are re-flowed by the rules in the module docblock.
 */
export function resolveItems<I extends LayoutGeometry>(
  items: I[],
  breakpoint: LayoutBreakpoint,
): ResolvedItem<I>[] {
  if (!Array.isArray(items) || items.length === 0) return [];

  if (breakpoint === 'lg') {
    return items.map((item) => ({ item, ...sanitize(item) }));
  }

  const ordered = readingOrder(items);
  const placed =
    breakpoint === 'sm' ? packPhone(ordered) : packSkyline(ordered, BREAKPOINT_COLUMNS.md);

  // Back to document order so the DOM (and therefore the tab order) follows
  // the same story the grid tells.
  return placed.sort((a, b) => a.y - b.y || a.x - b.x);
}

/** Either stored shape → `{tabs, items}`. Never mutates the input. */
export function normalizeSource<I extends LayoutGeometry, T extends LayoutTabLike>(
  source: LayoutSourceLike<I, T>,
): { tabs: T[]; items: I[]; form?: 'document' } {
  if (Array.isArray(source)) return { tabs: [], items: source };
  if (!source || typeof source !== 'object') return { tabs: [], items: [] };
  return {
    tabs: Array.isArray(source.tabs) ? source.tabs : [],
    items: Array.isArray(source.items) ? source.items : [],
    ...(source.form ? { form: source.form } : {}),
  };
}

/**
 * Items drawn on one tab. An item belongs to `tabId` when it names it — or,
 * when it names nothing (or a tab that no longer exists), to the FIRST tab.
 * That is what keeps a legacy document's untagged items visible after a
 * second tab is added.
 */
export function selectTabItems<I extends LayoutGeometry, T extends LayoutTabLike>(
  tabs: T[],
  items: I[],
  tabId: string | null,
): I[] {
  if (tabs.length === 0) return items;
  const known = new Set(tabs.map((tab) => tab.id));
  const isFirst = tabId === tabs[0].id;
  return items.filter((item) => {
    const owner = item.tabId !== undefined && known.has(item.tabId) ? item.tabId : null;
    return owner === null ? isFirst : owner === tabId;
  });
}

/**
 * The public contract: a layout document (either stored shape) plus a
 * viewport width in, every tab's resolved positions out — in document reading
 * order, tab by tab. All three channels resolve through here, which is what
 * makes a published dashboard look the same in the studio, in an embedded
 * iframe and on a shared link.
 */
export function resolveLayoutDoc<I extends LayoutGeometry, T extends LayoutTabLike>(
  source: LayoutSourceLike<I, T>,
  width: number,
): ResolvedLayout<I, T> {
  const breakpoint = breakpointForWidth(width);
  const { tabs, items, form } = normalizeSource<I, T>(source);
  const isDocument = form === 'document';
  const ids: Array<T | null> = tabs.length === 0 ? [null] : tabs;

  return {
    breakpoint,
    isDocument,
    columns: columnsForBreakpoint(breakpoint),
    tabs: ids.map((tab) => ({
      tab,
      id: tab === null ? null : tab.id,
      items: resolveItems(
        selectTabItems(tabs, items, tab === null ? null : tab.id),
        isDocument ? 'lg' : breakpoint,
      ),
    })),
  };
}

/**
 * The resolved cells of one tab. `null` selects the document's first (or
 * implicit) tab — the same fallback every channel already applies.
 */
export function resolvedTabItems<I extends LayoutGeometry, T extends LayoutTabLike>(
  resolved: ResolvedLayout<I, T>,
  tabId: string | null,
): ResolvedItem<I>[] {
  const match = resolved.tabs.find((tab) => tab.id === tabId);
  return (match ?? resolved.tabs[0])?.items ?? [];
}

/**
 * The document without some of its cards, by the key of each. The rows that only they had
 * close, and the other empty rows, which the author left, stay.
 */
export function withoutCards<I extends LayoutGeometry, T extends LayoutTabLike>(
  doc: { tabs: T[]; items: I[]; form?: 'document' },
  keyOf: (item: I) => string,
  gone: ReadonlySet<string>,
): { tabs: T[]; items: I[]; form?: 'document' } {
  if (gone.size === 0) return doc;
  const ids = doc.tabs.length === 0 ? [null] : doc.tabs.map((tab) => tab.id);
  const items = ids.flatMap((id) => {
    const onTab = selectTabItems(doc.tabs, doc.items, id);
    const left = onTab.filter((item) => !gone.has(keyOf(item)));
    const rowsOf = (cards: I[]) =>
      new Set(cards.flatMap((card) => Array.from({ length: card.h }, (_, i) => card.y + i)));
    const kept = rowsOf(left);
    const closed = [...rowsOf(onTab)].filter((row) => !kept.has(row));
    return left.map((item) => ({
      ...item,
      y: item.y - closed.filter((row) => row < item.y).length,
    }));
  });
  return { ...doc, items };
}

/** Pixel height of a cell spanning `rows` grid rows (RGL's own arithmetic). */
export function rowsToPx(rows: number): number {
  return rows * GRID_ROW_HEIGHT + (rows - 1) * GRID_GAP;
}
