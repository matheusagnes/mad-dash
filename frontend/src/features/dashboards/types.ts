import type { Look } from '@/shared/look';
import type { TableMeta } from '@/shared/table/reading';
import type { ResourcePermissions } from '@/features/access/permissions';
// Dashboard feature types — mirrors the backend contract:
//   Dashboard model  → backend/handlers/dashboards
//   layout/filters   → backend/engine/dashboard
//   widget endpoints → GET /api/v1/widgets, GET /api/v1/widgets/{ulid}/render
import type { Scenario, Source, Spot } from '@/shared/layout/sources';
import type { CardStyle } from '@/shared/blocks/card-style';
import type { TabIcon } from '@/shared/icons/tab-icons';
import type { CollectionRef } from '@/features/collections/types';
import type { Verification } from '@/features/governance/types';
import type { Block, TableBlock } from '@/shared/blocks/types';
import type { Place } from '@/shared/filters/places';

// ---- layout (layout_json) ----

/** Explicit filter→widget binding stored on a layout item (M3 edits it). */
export interface LayoutBinding {
  target: 'field' | 'param' | 'ignore';
  field?: string;
  op?: string;
  param?: string;
}

/** Geometry every layout item carries, plus the tab it lives on. */
export interface LayoutGeometry {
  x: number;
  y: number;
  w: number;
  h: number;
  /** Tab this item belongs to; absent = the first (or implicit) tab. */
  tabId?: string;
}

/** One widget grid cell: {widget: ulid, x: 0-11, y: >=0, w: 1-12, h: 1-40, bindings?}. */
export interface LayoutItem extends LayoutGeometry {
  /** Absent on documents written before text cards existed — read as 'widget'. */
  kind?: 'widget';
  widget: string;
  /** filterKey → binding (absent = auto-bind by name). */
  bindings?: Record<string, LayoutBinding>;
  /** Per-PLACEMENT presentation override, applied client-side over the block
   *  the server built (see shared/blocks/card-style). Absent on every document
   *  written before it existed. */
  style?: CardStyle;
  /** Other widgets in the same chart. */
  with?: Array<Source<LayoutBinding>>;
}

/** Tone of a `callout` text card — the block contract's CalloutIntent. */
export type TextTone = 'info' | 'pos' | 'warn' | 'neg';

/** A markdown note / heading / callout card. Carries no widget, renders locally. */
export interface TextItem extends LayoutGeometry {
  kind: 'text';
  /** Client-minted id, unique within the document (the grid key). */
  id: string;
  /** Markdown source, capped at 4000 chars by the server. */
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
  /** action and records only: the table or the procedure that they write in. */
  write?: string;
  /** action and records only: which column has the value of each filter, by the key of the filter. */
  limits?: Record<string, string>;
  /** live only: some quotes, or the number of a municipality for its weather. */
  live?: LiveChoice;
  /** sheet only: what somebody wrote. Whoever may not change the dashboard does not receive it. */
  sheet?: Sheet;
  /** sheet only: the results, calculated by the server. */
  block?: TableBlock;
  /** html only: the code that draws it, and the cards whose rows it sees, by its names for them. */
  html?: string;
  cards?: Record<string, string>;
  /** image only: the file, which who sees the dashboard may ask for. */
  picture?: string;
  /** Numbers over the picture. */
  spots?: Array<Spot<LayoutBinding>>;
  /** callout only — defaulted to 'info' server-side, absent on other variants. */
  tone?: TextTone;
  /** callout: an optional bold lead line. link, sheet and live: its name. Capped at 120 chars. */
  title?: string;
  /** link: the dashboard that it opens, or an https address. page: the address of the page. */
  dashboard?: string;
  url?: string;
  /** The reader may not see where it goes, or the site is not allowed. Never in the draft. */
  closed?: boolean;
}

export interface LiveChoice {
  quotes?: string[];
  city?: string;
}

/** A number, a text, or a formula that starts with =. */
export type SheetCell = string | number | null;

export interface SheetFormat {
  kind: 'number' | 'currency' | 'percent';
  decimals?: number;
  currency?: string;
}

export interface Sheet {
  columns: Array<{ label: string; format?: SheetFormat }>;
  rows: SheetCell[][];
}

export type AnyLayoutItem = LayoutItem | TextItem;

/** One dashboard tab. Titles are capped at 60 chars server-side. */
export interface DashboardTab {
  id: string;
  title: string;
  /** One of shared/icons/tab-icons::TAB_ICONS; absent = no glyph. */
  icon?: TabIcon;
}

/**
 * The layout DOCUMENT. `tabs: []` means a single implicit tab and no tab bar.
 */
export interface LayoutDoc {
  tabs: DashboardTab[];
  items: AnyLayoutItem[];
  /** The reader applies the filters with a button. */
  manualFilters?: boolean;
  /** Not wider than a page. Without it, as wide as the screen. */
  width?: 'fixed';
  /** Where the filters are, when not in a bar over the cards. */
  filterBar?: 'side' | 'floating';
  scenarios?: Scenario[];
  /** A text with cards in it, in one column. It never changes for a dashboard. */
  form?: 'document';
  /** The questions that the texts have numbers of. */
  figures?: LayoutFigure[];
}

/** Gives a name to a question, for the texts to tell its numbers: {{revenue.s1.total}}. */
export interface LayoutFigure {
  key: string;
  widget: string;
  /** As in a card. The ones of the card are used when the question has one too. */
  bindings?: Record<string, LayoutBinding>;
}

/** The numbers that a text may tell of one series of a question. Their names begin with the key. */
export interface FigureSeries {
  key: string;
  metric: string;
  figures: Record<string, string>;
}

/**
 * What the server may send as `layout`: the current document, or the LEGACY
 * bare item list still stored by dashboards (and frozen in version snapshots)
 * from before tabs existed. Always read it through lib/layout's normalizeDoc.
 */
export type LayoutSource = LayoutDoc | AnyLayoutItem[];

// ---- filters (filters_json) ----

export type DashboardFilterType =
  | 'text'
  | 'number'
  | 'date'
  | 'date_range'
  | 'select'
  | 'boolean'
  /** By day, week or month: it changes how the charts group their dates. */
  | 'period'
  /** A place, whose name is written in full. */
  | 'location'
  /** The whole number or code of something. */
  | 'id';

export interface DashboardFilterOption {
  value: string;
  label: string;
}

export interface DashboardFilterOptionsSource {
  dataset: string;
  field: string;
  limit: number;
  /** Filters that leave fewer options, by key, and the field that each one is about. */
  by?: Record<string, string>;
}

export interface DashboardFilterDef {
  key: string;
  label: string;
  type: DashboardFilterType;
  multiple?: boolean;
  options?: DashboardFilterOption[];
  optionsSource?: DashboardFilterOptionsSource;
  default?: string | number | boolean | Array<string | number | boolean>;
  required?: boolean;
  /** Of a location. */
  place?: Place;
  /** The name that some filters are under. */
  group?: string;
  /** The note or the widget that shows it, instead of the bar. */
  in?: string;
  /** The choice goes along to the other dashboards that have this filter. */
  session?: boolean;
}

// ---- dashboards ----

export interface DashboardSummary {
  /** The layout, the filters or the version cannot be read. */
  unreadable?: boolean;
  permissions?: ResourcePermissions;
  ulid: string;
  name: string;
  slug: string;
  description: string | null;
  /** Absent for a dashboard with a grid of cards. */
  form?: 'document';
  /** The folder this dashboard is filed under (null/absent = uncollected). */
  collection?: CollectionRef | null;
  widgetsCount: number;
  publishedAt: string | null;
  draftUpdatedAt: string | null;
  updatedAt: string | null;
  /**
   * Governance (see features/governance): this user's star, the org-wide pin
   * and the verified badge — which EXPIRES when a new version is published.
   */
  favorite?: boolean;
  pinned?: boolean;
  verification?: Verification | null;
}

export interface Dashboard {
  /** Some filter reads something hidden from this person, who cannot rearrange it. */
  withheld?: boolean;
  permissions?: ResourcePermissions;
  ulid: string;
  name: string;
  slug: string;
  description: string | null;
  collection?: CollectionRef | null;
  layout: LayoutSource;
  filters: DashboardFilterDef[];
  /** Viewer auto-refresh cadence in seconds; null = off. */
  refreshIntervalS?: number | null;
  /** The name of the theme that was chosen for it. */
  theme?: string | null;
  /** What it is drawn with, absent when nobody chose anything. */
  look?: Look;
  /** What the person left in the filters the last time. Not in the draft. */
  chosenFilters?: Record<string, string>;
  /** Timeline ulids annotating this dashboard's charts; null = all applicable. */
  timelines?: string[] | null;
  publishedAt: string | null;
  /**
   * The version NUMBER the resolution serves once published, null otherwise
   * (the server sends a bare integer — not an object).
   */
  publishedVersion?: number | null;
  /** The customer that its collection is of. */
  customer?: { ulid: string; name: string } | null;
  /** Some card reads the database of each customer, so somebody chooses whose numbers to see. */
  perCustomer?: boolean;
  /** Copies of it are made for the customers. */
  template?: boolean;
  draftUpdatedAt: string | null;
  createdAt: string | null;
  updatedAt: string | null;
  /** Governance — same three signals the summary carries. */
  favorite?: boolean;
  pinned?: boolean;
  verification?: Verification | null;
}

// ---- versions (M3) ----

export type DashboardVersionSource = 'publish' | 'rollback' | 'manual';

/** One row of GET /dashboards/{ulid}/versions. */
export interface DashboardVersionSummary {
  ulid: string;
  version: number;
  source: DashboardVersionSource;
  notes: string | null;
  createdBy: { ulid?: string; name: string } | null;
  createdAt: string | null;
  /** True for the version published_version_id points at. */
  current: boolean;
}

/** Widget metadata frozen inside a version snapshot (name for ghost cards). */
export interface VersionWidgetMeta {
  ulid: string;
  name: string;
  kind: string;
}

/**
 * The frozen document of GET /dashboards/{ulid}/versions/{version}, FLATTENED
 * by dashboardsApi.version: the wire payload is the version row plus a nested
 * `snapshot` object whose `widgets` is a ulid-keyed MAP (VersionSnapshotter).
 */
export interface DashboardVersionSnapshot {
  version: number;
  /** Frozen in whatever shape it was published with — never migrated. */
  layout: LayoutSource;
  filters: DashboardFilterDef[];
  widgets: VersionWidgetMeta[];
  createdAt?: string | null;
}

/** Raw GET /dashboards/{ulid}/versions/{version} payload (pre-flattening). */
export interface DashboardVersionDetail extends DashboardVersionSummary {
  snapshot?: {
    layout?: LayoutSource;
    filters?: DashboardFilterDef[];
    widgets?: Record<string, { name?: string; kind?: string }>;
  } | null;
}

// ---- share / embed (M3) ----

export interface ShareMember {
  ulid: string;
  name: string;
  email: string;
  role: string;
}

/** GET/PUT /dashboards/{ulid}/share. Members are read-only recipients. */
/**
 * GET/PUT /dashboards/{ulid}/share.
 *
 * These names are the SERVER's: the
 * studio used to invent `{mode, allowedOrigins}` here, which made every read
 * hand the modal `undefined` and every write a no-op the API silently
 * discarded. Both fields are optional on the wire so a partial or older
 * payload degrades instead of blanking the page.
 */
export interface DashboardShare {
  /** Org-wide read access: every member may open the dashboard. */
  orgShare?: boolean;
  /** CORS allowlist for the embed channel. */
  embedOrigins?: string[];
  /** The raw share rows, for anything that needs more than the two flags. */
  shares?: unknown[];
  members?: ShareMember[];
}

/**
 * An ACTIVE public link: the one of the whole dashboard, or of one of its cards.
 * `url` is built server-side from the studio origin so the copy button never
 * has to guess where this install is served from.
 */
export interface PublicLink {
  /** Whose databases it reads, where each customer has its own. */
  customer?: { ulid: string; name: string } | null;
  /** The only card that it opens, or null for the whole dashboard. */
  widget: string | null;
  /** It opens nothing, because of data access or of what was published since. It has no url. */
  closed?: boolean;
  /** It is closed because it has something of another customer now, until somebody saves it. */
  waits?: boolean;
  hasPassword: boolean;
  /** YYYY-MM-DD, the last day in which it works. Over says that it passed. */
  lastDay: string | null;
  over: boolean;
  visits: number;
  lastVisitedAt: string | null;
  token: string;
  url: string;
  enabled: boolean;
  /** Embedded read-only assistant on this link — spends the ORG's AI key. */
  ai: boolean;
  /** Whether visitors may take the results out in a file. */
  downloads?: boolean;
  /** Whether the charts show the goals of the organization. */
  goals?: boolean;
  /** Whether the events of a timeline show their numbers. */
  numbers?: boolean;
  createdAt: string | null;
  revokedAt: string | null;
}

/** POST /dashboards/{ulid}/public-link body. It also changes the link that there is. */
export interface PublicLinkPayload {
  widget?: string | null;
  customerUlid?: string;
  /** Null takes it away. */
  password?: string | null;
  lastDay?: string | null;
  ai?: boolean;
  downloads?: boolean;
  goals?: boolean;
  numbers?: boolean;
}

export interface EmbedTokenSummary {
  jti: string;
  customer?: { ulid: string; name: string } | null;
  widget?: string | null;
  subject: string | null;
  expiresAt: string | null;
  createdAt: string | null;
  lastUsedAt: string | null;
  /** Whether this token may use the embedded assistant. */
  ai?: boolean;
  downloads?: boolean;
  /** What else it was given. */
  can?: EmbedAbility[];
  /** Of a timeline: whether the events show their numbers. */
  numbers?: boolean;
}

/** POST /dashboards/{ulid}/embed-token body. */
export interface EmbedTokenPayload {
  /** Whose databases it reads. It is in the token, and the page that embeds cannot change it. */
  customerUlid?: string;
  /** The only card that it opens. */
  widget?: string;
  ttl?: number;
  subject?: string;
  /** Locked params — un-overridable inside the embed (row-level security). */
  params?: Record<string, string>;
  /** Filter keys the embed viewer may change. */
  allow?: string[];
  /** Follow the latest published version instead of pinning the current one. */
  latest?: boolean;
  /**
   * Let the embedded, read-only assistant answer questions inside the embed.
   * Off unless asked for: every answer spends the ORGANIZATION's AI key.
   */
  ai?: boolean;
  /** Whether the viewer may make files of what they see. On unless this person may not. */
  downloads?: boolean;
  /** Show the goals of the organization in the charts. */
  goals?: boolean;
  /** The tables and procedures of the dashboard that the visitor may write in. */
  writes?: string[];
  /** What else it lets the viewer or the page do. Nothing unless asked for. */
  can?: EmbedAbility[];
}

export const EMBED_ABILITIES = ['drill', 'explore', 'hooks', 'translations'] as const;
export type EmbedAbility = (typeof EMBED_ABILITIES)[number];

export interface EmbedTokenCreated {
  token: string;
  expiresIn: number;
  /** Cards that read sources which the locked values do not filter. */
  readsOthers?: string[];
}

// ---- widgets (library + render) ----

export interface WidgetSummary {
  ulid: string;
  name: string;
  kind: 'model' | 'sql' | 'pivot';
  description: string | null;
  /** kind=model|pivot: the dataset the spec compiles against (binding matrix). */
  dataset?: { ulid: string; name: string } | null;
  /** Params declared by the spec (binding matrix + detected-params chips). */
  params?: WidgetParamDef[];
}

/** Param declared by a widget spec (feeds the auto filter defs fallback).
 *  M1: no endpoint exposes these yet — see effectiveFilterDefs in lib/params. */
export interface WidgetParamDef {
  name: string;
  label?: string;
  kind?: 'search' | 'select';
  type?: string;
  options?: Array<string | number>;
  default?: DashboardFilterDef['default'] | null;
  required?: boolean;
  multiple?: boolean;
}

export interface RenderColumn {
  name: string;
  type?: string;
  [key: string]: unknown;
}

export interface WidgetRenderMeta {
  rowCount?: number;
  truncated?: boolean;
  /** The page of a table, and what may be asked of its columns. */
  table?: TableMeta;
  execMs?: number;
  /**
   * Present only when the render was answered from a MATERIALIZED dataset:
   * the instant that copy was produced. The cell shows it verbatim ("Dados de
   * HH:MM") — a copy that does not say how old it is would be worse than no
   * copy at all.
   */
  materializedAt?: string;
  /**
   * 'materialized' when routed to the managed store, 'rollup' when a
   * PRE-AGGREGATION answered; absent for live reads.
   */
  dataSource?: string;
  /**
   * The pre-aggregation that answered, when one did. The cell names it next
   * to the freshness badge: a query that silently comes back a hundred times
   * faster is a query nobody can verify.
   */
  rollup?: { ulid: string; name: string };
  [key: string]: unknown;
}

/** GET /widgets/{ulid}/render → {data: {widget, block, columns}, meta}. */
export interface WidgetRenderResult {
  widget: { ulid: string; name: string; kind: string; permissions?: ResourcePermissions };
  block: Block;
  columns: RenderColumn[];
  meta: WidgetRenderMeta;
}
