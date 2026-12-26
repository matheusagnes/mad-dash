/**
 * Per-PLACEMENT presentation override for a dashboard cell.
 *
 * Two layers, split on purpose:
 *
 *  1. `widget.spec.display.style` — everything that is a property OF THE
 *     METRIC (format, invert, unit, info, caption, …). It travels with the
 *     widget to its edit page, to other dashboards, to fullscreen, to alerts
 *     and to CSV. A currency that reads as BRL on one dashboard and as a bare
 *     number on another would be a data-integrity bug.
 *
 *  2. `layoutItem.style` — this file. A CLOSED whitelist of presentation-only
 *     keys, owned by the dashboard, so a row of five KPI cards can be five
 *     colors without cloning the widget five times (Metabase's card-level
 *     viz-settings override, same idea).
 *
 * It is applied CLIENT-SIDE, never on the server: the render cache is keyed on
 * spec_hash + params + limit, so a server-side override would fragment the
 * cache per placement. Which also makes every override Tier B — instant, no
 * refetch, and the only traffic is the layout autosave that already exists.
 *
 * Lives in shared/ because all three entries need it and neither `src/embed`
 * nor `src/public-page` may import `@/features` (check-shared-css.mjs).
 */
import type { Block } from './types';

export const CARD_STYLE_KEYS = [
  'accent',
  'variant',
  'spark',
  'columns',
  'hideTitle',
  'hideEmpty',
] as const;

export interface CardStyle {
  /** Accent color: a CSS color or, preferably, `var(--c-N)`. */
  accent?: string;
  /** Block-specific layout variant ('kpi' for trend, 'boxed' for kpis). */
  variant?: string;
  /** trend: sparkline shape. */
  spark?: 'line' | 'area' | 'none';
  /** kpis: fixed grid column count 1–6. */
  columns?: number;
  /** Cell chrome, not a block field: hide the cell header and let the block
   *  draw its own title instead (what the KPI-card variant wants). */
  hideTitle?: boolean;
  /** The card is not there while its answer has no rows. An error always shows. */
  hideEmpty?: boolean;
}

/**
 * Whether an answer came without rows. Not when the reader left none with the conditions of
 * the table itself, which would take away the way back.
 */
export const hasNoRows = (
  meta: { rowCount?: number } | undefined,
  reading?: { where?: unknown[] },
): boolean => meta?.rowCount === 0 && !reading?.where?.length;

/** Block types that understand each override key. */
const APPLIES: Record<string, ReadonlyArray<Block['type']>> = {
  accent: ['trend'],
  variant: ['trend', 'kpis'],
  spark: ['trend'],
  columns: ['kpis'],
};

/**
 * Overlay a placement override onto an ALREADY-VALIDATED block.
 *
 * Pure and total: an absent override, an unknown block type or an override key
 * the type does not understand all return the input untouched. It never
 * mutates its argument.
 */
export function applyCardStyle(block: Block, style?: CardStyle): Block {
  if (!style) return block;

  const patch: Record<string, unknown> = {};
  for (const key of CARD_STYLE_KEYS) {
    if (key === 'hideTitle') continue; // cell chrome — not a block field
    const value = style[key];
    if (value === undefined) continue;
    if (!APPLIES[key]?.includes(block.type)) continue;
    patch[key] = value;
  }

  return Object.keys(patch).length ? ({ ...block, ...patch } as Block) : block;
}
