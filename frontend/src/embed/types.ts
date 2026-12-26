// Embed contract types — the iframe's OWN mirror of the backend embed
// endpoints (GET {apiBase}/dashboards/{ulid} and GET .../widgets/{ulid}/render
// under the snapshot pinned by the embed JWT).
//
// These shapes intentionally DUPLICATE src/features/dashboards/types.ts: the
// embed entry must never import from @/features (bundle isolation, enforced by
// scripts/check-shared-css.mjs), so the contract is restated here. Only the
// embed-specific `locked` flag on filter defs is new — locked filters come
// from the token's `params` claim or absence from `allow`, enforced server-side; the UI merely
// shows them read-only.
import type { Formats } from '@/shared/formats';
import type { TableMeta } from '@/shared/table/reading';
import type { Scenario, Source, Spot } from '@/shared/layout/sources';
import type { CardStyle } from '@/shared/blocks/card-style';
import type { Askable } from '@/shared/points/AskPanel';
import type { Block, TableBlock } from '@/shared/blocks/types';
import type { Place } from '@/shared/filters/places';
import type { AssistantFace, Brand, Look } from '@/shared/look';

/** Explicit filter→widget binding stored on a layout item. */
export interface EmbedLayoutBinding {
  target: 'field' | 'param' | 'ignore';
  field?: string;
  op?: string;
  param?: string;
}

interface EmbedGeometry {
  x: number;
  y: number;
  w: number;
  h: number;
  /** Tab this item belongs to; absent = the first (or implicit) tab. */
  tabId?: string;
}

/** One widget grid cell: {widget: ulid, x: 0-11, y: >=0, w: 1-12, h: 1-40}. */
export interface EmbedLayoutItem extends EmbedGeometry {
  /** Absent in snapshots frozen before text cards existed — read as 'widget'. */
  kind?: 'widget';
  widget: string;
  /** filterKey → binding (absent = auto-bind by name). */
  bindings?: Record<string, EmbedLayoutBinding>;
  /** Per-placement presentation override (shared/blocks/card-style). */
  style?: CardStyle;
  /** Other widgets in the same chart. */
  with?: Array<Source<EmbedLayoutBinding>>;
}

/** A markdown note / heading / callout card. Carries no widget, renders locally. */
export interface EmbedTextItem extends EmbedGeometry {
  kind: 'text';
  id: string;
  text: string;
  variant:
    | 'text'
    | 'heading'
    | 'callout'
    | 'link'
    | 'image'
    | 'page'
    | 'action'
    | 'records'
    | 'sheet'
    | 'live'
    | 'html';
  /** html only: the code that draws it, and the cards whose rows it sees, by its names for them. */
  html?: string;
  cards?: Record<string, string>;
  /** action and records only: the table or the procedure that they write in. */
  write?: string;
  /** action and records only: which column has the value of each filter, by the key of the filter. */
  limits?: Record<string, string>;
  /** sheet only: the results, without the formulas. */
  block?: TableBlock;
  /** image only: the file, asked for with the dashboard. */
  picture?: string;
  /** Numbers over the picture. */
  spots?: Array<Spot<EmbedLayoutBinding>>;
  /** callout only. Absent in snapshots frozen before callout cards existed. */
  tone?: 'info' | 'pos' | 'warn' | 'neg';
  title?: string;
  /** link only: an address outside. The ones of other dashboards do not come. */
  url?: string;
  closed?: boolean;
}

export type EmbedAnyItem = EmbedLayoutItem | EmbedTextItem;

export interface EmbedTab {
  id: string;
  title: string;
  /** One of shared/icons/tab-icons::TAB_ICONS; absent = no glyph. */
  icon?: string;
}

export interface EmbedLayoutDoc {
  tabs: EmbedTab[];
  items: EmbedAnyItem[];
  /** The person applies the filters with a button. */
  manualFilters?: boolean;
  /** Not wider than a page. Without it, as wide as the screen. */
  width?: 'fixed';
  /** Where the filters are, when not in a bar over the cards. */
  filterBar?: 'side' | 'floating';
  scenarios?: Scenario[];
  /** A text with cards in it, in one column. */
  form?: 'document';
  /** The questions that the texts have numbers of. */
  figures?: Array<{ key: string; widget: string }>;
}

/**
 * What a snapshot may carry as `layout`. Versions are IMMUTABLE, so a
 * dashboard published before tabs existed keeps serving the legacy bare item
 * list forever — the embed must read both (see lib/layout's normalizeDoc).
 */
export type EmbedLayoutSource = EmbedLayoutDoc | EmbedAnyItem[];

export type EmbedFilterType =
  'text' | 'number' | 'date' | 'date_range' | 'select' | 'boolean' | 'period' | 'location' | 'id';

export interface EmbedFilterOption {
  value: string;
  label: string;
}

export interface EmbedFilterDef {
  key: string;
  label: string;
  type: EmbedFilterType;
  multiple?: boolean;
  options?: EmbedFilterOption[];
  /** Its options are asked for, and depend on the filters with these keys. */
  choices?: { by: string[] };
  default?: string | number | boolean | Array<string | number | boolean>;
  required?: boolean;
  place?: Place;
  group?: string;
  /** The note or the widget that shows it. */
  in?: string;
  /** Pinned by the token or not allow-listed — read-only chip in the UI. */
  locked?: boolean;
  /** Read-only destinations have distinct token-pinned values. */
  fixedPerWidget?: boolean;
}

export interface EmbedWidgetSummary {
  ulid: string;
  name: string;
  kind: string;
}

/** GET {apiBase}/dashboards/{ulid} → data. */
export interface EmbedDashboard {
  name: string;
  /** The token opens one card, and not a dashboard. */
  single?: boolean;
  layout: EmbedLayoutSource;
  filters: EmbedFilterDef[];
  widgets: EmbedWidgetSummary[];
  /**
   * Auto-refresh cadence in seconds (null/absent = off). A LIVE dashboard
   * setting, not part of the frozen snapshot: changing it reaches existing
   * embeds without a republish.
   */
  refreshIntervalS?: number | null;
  /** Where the days of the organization begin, or null for UTC. */
  timezone?: string | null;
  /** Left out while dates and numbers follow the language. */
  formats?: Formats;
  /** Left out when the organization chose nothing. */
  assistant?: AssistantFace;
  brand?: Brand;
  look?: Look;
  /** The colors of the organization for its charts, when it chose them. */
  palette?: string[];
  /**
   * The language the WORKSPACE publishes in ('pt-BR' | 'en' | 'es' | 'fr'), or
   * null/absent when it never chose one. The HOST still outranks it
   * (host:init.locale is a deliberate decision by whoever embedded the
   * iframe); this only replaces the reader's browser as the fallback.
   */
  locale?: string | null;
  /**
   * Folded in from `meta.ai` by api.ts::getDashboard — the embedded assistant
   * is enabled for THIS token. False/absent means the assistant module is
   * never even fetched (EmbedApp lazy-imports it behind this flag).
   */
  aiEnabled?: boolean;
  /** Whether this token lets results leave in a file (`meta.downloads`). */
  downloads?: boolean;
  /** What else this token was given (`meta.can`). */
  can?: string[];
}

export interface EmbedRenderMeta {
  rowCount?: number;
  truncated?: boolean;
  /** The page of a table, and what may be asked of its columns. */
  table?: TableMeta;
  execMs?: number;
  /** What the visitor may ask in place of what the card does. */
  ask?: Askable;
  [key: string]: unknown;
}

/** GET {apiBase}/widgets/{ulid}/render?params={json} → {data, meta}. */
export interface EmbedRenderResult {
  widget: { ulid: string; name: string; kind: string };
  block: Block;
  meta: EmbedRenderMeta;
}
