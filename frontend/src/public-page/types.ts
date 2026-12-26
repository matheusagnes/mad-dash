// Public-page contract types — this entry's OWN mirror of the public
// endpoints (GET /api/public/v1/dashboards/{token} and
// GET .../dashboards/{token}/widgets/{ulid}/render), which serve the
// dashboard's CURRENT PUBLISHED snapshot and nothing else.
//
// These shapes intentionally DUPLICATE src/features/dashboards/types.ts: a
// standalone entry must never import from @/features (bundle isolation,
// enforced by scripts/check-shared-css.mjs), so the contract is restated here.
//
// Two deliberate absences versus the embed twin: there is no `locked` flag on
// filters (a public link pins nothing — every published filter is adjustable)
// and no dashboard ulid (the page addresses everything by token).
import type { Formats } from '@/shared/formats';
import type { TableMeta } from '@/shared/table/reading';
import type { Scenario, Source, Spot } from '@/shared/layout/sources';
import type { CardStyle } from '@/shared/blocks/card-style';
import type { Block, EventNumber, TableBlock } from '@/shared/blocks/types';
import type { Place } from '@/shared/filters/places';
import type { AssistantFace, Brand, Look } from '@/shared/look';

/** A timeline behind a link: GET /api/public/v1/timelines/{token}. */
export interface PublicTimeline {
  name: string;
  description: string | null;
  icon: string;
  color: string;
  /** From the last one. */
  events: PublicEvent[];
  /** There are older ones, which are not here. */
  more: boolean;
  locale: string | null;
  timezone: string | null;
  formats?: Formats;
  brand?: Brand;
  look?: Look;
}

export interface PublicEvent {
  title: string;
  description: string | null;
  icon: string;
  color: string;
  /** YYYY-MM-DD, or YYYY-MM-DDTHH:mm, on the clock of the organization. */
  at: string;
  allDay: boolean;
  number?: EventNumber;
}

/** Explicit filter→widget binding stored on a layout item. */
export interface PublicLayoutBinding {
  target: 'field' | 'param' | 'ignore';
  field?: string;
  op?: string;
  param?: string;
}

interface PublicGeometry {
  x: number;
  y: number;
  w: number;
  h: number;
  /** Tab this item belongs to; absent = the first (or implicit) tab. */
  tabId?: string;
}

/** One widget grid cell: {widget: ulid, x: 0-11, y: >=0, w: 1-12, h: 1-40}. */
export interface PublicLayoutItem extends PublicGeometry {
  /** Absent in snapshots frozen before text cards existed — read as 'widget'. */
  kind?: 'widget';
  widget: string;
  /** filterKey → binding (absent = auto-bind by name). */
  bindings?: Record<string, PublicLayoutBinding>;
  /** Per-placement presentation override (shared/blocks/card-style). */
  style?: CardStyle;
  /** Other widgets in the same chart. */
  with?: Array<Source<PublicLayoutBinding>>;
}

/** A markdown note / heading / callout card. Carries no widget, renders locally. */
export interface PublicTextItem extends PublicGeometry {
  kind: 'text';
  id: string;
  text: string;
  variant: 'text' | 'heading' | 'callout' | 'link' | 'image' | 'page' | 'sheet' | 'live' | 'html';
  /** sheet only: the results, without the formulas. */
  block?: TableBlock;
  /** html only: the code that draws it, and the cards whose rows it sees, by its names for them. */
  html?: string;
  cards?: Record<string, string>;
  /** image only: the file, asked for with the dashboard. */
  picture?: string;
  /** Numbers over the picture. */
  spots?: Array<Spot<PublicLayoutBinding>>;
  /** callout only. Absent in snapshots frozen before callout cards existed. */
  tone?: 'info' | 'pos' | 'warn' | 'neg';
  title?: string;
  /** link only: an address outside. The ones of other dashboards do not come. */
  url?: string;
  closed?: boolean;
}

export type PublicAnyItem = PublicLayoutItem | PublicTextItem;

export interface PublicTab {
  id: string;
  title: string;
  /** One of shared/icons/tab-icons::TAB_ICONS; absent = no glyph. */
  icon?: string;
}

export interface PublicLayoutDoc {
  tabs: PublicTab[];
  items: PublicAnyItem[];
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
 * list forever — the page must read both (see lib/layout's normalizeDoc).
 */
export type PublicLayoutSource = PublicLayoutDoc | PublicAnyItem[];

export type PublicFilterType =
  'text' | 'number' | 'date' | 'date_range' | 'select' | 'boolean' | 'period' | 'location' | 'id';

export interface PublicFilterOption {
  value: string;
  label: string;
}

export interface PublicFilterDef {
  key: string;
  label: string;
  type: PublicFilterType;
  multiple?: boolean;
  options?: PublicFilterOption[];
  /** Its options are asked for, and depend on the filters with these keys. */
  choices?: { by: string[] };
  default?: string | number | boolean | Array<string | number | boolean>;
  required?: boolean;
  place?: Place;
  group?: string;
  /** The note or the widget that shows it. */
  in?: string;
}

export interface PublicWidgetSummary {
  ulid: string;
  name: string;
  kind: string;
}

/** GET /api/public/v1/dashboards/{token} → data. */
export interface PublicDashboard {
  /** The link opens one card, and not a dashboard. */
  single?: boolean;
  name: string;
  description?: string | null;
  /** Published version number — shown in the footer so a viewer can cite it. */
  version: number;
  layout: PublicLayoutSource;
  filters: PublicFilterDef[];
  widgets: PublicWidgetSummary[];
  /**
   * Auto-refresh cadence in seconds (null/absent = off). A LIVE dashboard
   * setting, not part of the frozen snapshot: changing it reaches open public
   * pages without a republish.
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
   * null/absent when it never chose one. It outranks the visitor's browser —
   * see the precedence note in i18n.ts.
   */
  locale?: string | null;
  /**
   * Folded in from `meta.ai` by api.ts::getDashboard — the assistant is
   * enabled for THIS link. False/absent means the assistant module is never
   * even fetched (PublicApp lazy-imports it behind this flag).
   */
  aiEnabled?: boolean;
  /** Whether this link lets results leave in a file (`meta.downloads`). */
  downloads?: boolean;
}

export interface PublicRenderMeta {
  rowCount?: number;
  truncated?: boolean;
  /** The page of a table, and what may be asked of its columns. */
  table?: TableMeta;
  execMs?: number;
  [key: string]: unknown;
}

/** GET .../widgets/{ulid}/render?params={json} → {data, meta}. */
export interface PublicRenderResult {
  widget: { ulid: string; name: string; kind: string };
  block: Block;
  meta: PublicRenderMeta;
}
