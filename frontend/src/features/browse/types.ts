/**
 * Frontend mirror of the /api/v1/browse endpoints.
 *
 * A table is addressed by the PAIR (connection ulid, table name) — never by a
 * path segment, because table names legitimately contain characters a URL path
 * does not survive.
 */

import type { TableKind } from '@/features/metadata/types';

export interface BrowseDataSource {
  ulid: string;
  name: string;
  engine: string;
  status: string;
  tablesCount: number;
  syncedAt: string | null;
  /** Nothing indexed yet — the UI offers a live introspection instead of an
   *  empty page. */
  cold: boolean;
}

export interface BrowseTableRef {
  dataSource: { ulid: string | null; name: string | null; engine: string | null };
  /** The connection's database (the grouping level above tables). */
  schema: string | null;
  name: string;
  type: 'table' | 'view';
  rowEstimate: number | null;
  columnsCount: number;
  syncedAt: string | null;
  /**
   * Table metadata (advisory presentation — see features/metadata).
   * `displayName` is null when nobody renamed the table, so the UI falls back
   * to the physical `name` rather than to a label the server invented.
   */
  displayName?: string | null;
  description?: string | null;
  /** Columns an admin hid — dropped from the preview payload. */
  hiddenColumns?: number;
  /** What its rows are. */
  kind?: TableKind | null;
  /** Only for who makes content: readers do not find it. */
  internal?: boolean;
  library?: boolean;
}

export interface DictionaryColumn {
  name: string;
  label: string;
  description: string | null;
  nativeType: string;
  type: 'string' | 'number' | 'date' | 'datetime' | 'boolean';
  semanticType: string | null;
  isPrimary: boolean;
  /** A sum of it means nothing. */
  notAdditive: boolean;
  fk: { table: string } | null;
}

export interface TableDictionary {
  table: BrowseTableRef;
  owner: { ulid: string; name: string } | null;
  columns: DictionaryColumn[];
}

export interface BrowseTableRow extends BrowseTableRef {
  /**
   * Columns that matched the search term (empty when browsing). Rendered with
   * their display name when one exists, and hidden columns never appear.
   */
  matchedColumns: string[];
}

export interface BrowsePageMeta {
  page: number;
  perPage: number;
  total: number;
}

/**
 * One result column of a preview. `name` is always the PHYSICAL column (the
 * client still needs it to address the column); `label` is what a human reads
 * — the admin's display name, or the physical name when there is none.
 *
 * `fk` marks a column whose cells carry the TARGET's label instead of the raw
 * id. That substitution is presentation only: the widget spec, the SQL and the
 * stored data are untouched.
 */
export interface PreviewColumn {
  name: string;
  type: string;
  label?: string;
  description?: string | null;
  semanticType?: string;
  formatOptions?: { currency?: string; decimals?: number; compact?: boolean };
  fk?: { table: string; labelColumn: string };
}

export interface TablePreview {
  table: BrowseTableRef;
  columns: PreviewColumn[];
  rows: unknown[][];
  meta: {
    rowCount: number;
    limit: number;
    truncated: boolean;
    truncatedCells: boolean;
    execMs: number | null;
    rowEstimate: number | null;
    estimated: boolean;
    /** Columns an admin hid — selected by the query, dropped from the payload. */
    hiddenColumns?: number;
    /** Columns showing a foreign key's label instead of its raw id. */
    remappedColumns?: number;
  };
}

/** `ok` carries columns; the other two are why they are missing. */
export type ProfileStatus = 'ok' | 'unavailable' | 'skipped_wide';

export interface ProfileColumn {
  name: string;
  /** Display name from the table metadata (falls back to `name`). */
  label?: string;
  type: 'string' | 'number' | 'date' | 'datetime' | 'boolean';
  nativeType: string;
  sampledRows: number;
  nonNull: number | null;
  nullPercent: number | null;
  distinctCount: number | null;
  min: string | number | boolean | null;
  max: string | number | boolean | null;
}

export interface TableProfile {
  status: ProfileStatus;
  columns: ProfileColumn[];
  meta: {
    sampled: boolean;
    sampleRows?: number;
    profiledColumns?: number;
    columnsCount?: number;
    skipOverColumns?: number;
    reason?: string;
    budgetExceeded?: boolean;
    cache?: 'hit' | 'miss';
  };
}

/** Provenance of an auto-generated dashboard (null = built by hand). */
export interface XrayRunInfo {
  dashboard: string;
  dataset: string | null;
  datasetGenerated: boolean;
  sourceTable: string | null;
  widgets: string[];
  createdAt: string | null;
  /** Only who made it, or an administrator, may. */
  canDiscard?: boolean;
}

export interface XrayResult {
  dashboardUlid: string;
  run: XrayRunInfo;
}

/**
 * Naming vocabulary the server composes generated widget titles from. The API
 * has no translation catalog, so the studio sends the words in the reader's
 * language and the server assembles "Receita por país" from them.
 */
/**
 * The naming vocabulary the server composes GENERATED CONTENT from — widget
 * titles ("Receita por país") and the metric labels of a generated model
 * ("Soma de total"). The API has no translation catalog, so the studio sends
 * these words in the reader's language.
 */
export interface XrayLabels {
  kpis: string;
  rowCount: string;
  overTime: string;
  by: string;
  sample: string;
  /** Metric-label half, also accepted by POST /browse/models. */
  sum: string;
  avg: string;
  of: string;
}

/** The subset POST /browse/models understands (it builds no widgets). */
export type ModelLabels = Pick<XrayLabels, 'rowCount' | 'sum' | 'avg' | 'of'>;

export const BROWSE_MIN_SEARCH = 2;
