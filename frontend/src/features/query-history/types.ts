/**
 * Frontend mirror of the query-history contract
 * (App\Http\Controllers\Api\V1\QueryRunController):
 *
 *   GET /api/v1/query-runs         list — paginated, filtered, ordered
 *   GET /api/v1/query-runs/{id}    one run, statement included
 *   GET /api/v1/query-runs/stats   admin rollup
 *
 * THE STATEMENT ONLY EXISTS ON THE DETAIL. A list row deliberately has no
 * `statement` field at all — the server never selects the column on that path
 * — which is why restoring a query into the editor is a click that FETCHES,
 * not a value already sitting in the list. That round trip is the feature
 * working as designed, not a missing optimization.
 */

/** Orderings the list endpoint accepts; `slowest` is the slow-query view. */
export const QUERY_RUN_SORTS = ['recent', 'oldest', 'slowest', 'fastest'] as const;
export type QueryRunSort = (typeof QUERY_RUN_SORTS)[number];

/** Windows the performance panel offers, in days. */
export const QUERY_STATS_PERIODS = [7, 30, 90] as const;
export type QueryStatsPeriod = (typeof QUERY_STATS_PERIODS)[number];

export interface QueryRunSubject {
  ulid: string;
  name: string | null;
  engine?: string | null;
  /** The connector/widget was deleted; its history outlives it. */
  deleted: boolean;
}

/** One row of the history. Never carries SQL. */
export interface QueryRun {
  id: number;
  /** render | preview | explain | introspect | test | embed | public | … */
  source: string;
  status: 'ok' | 'error';
  rowCount: number | null;
  execMs: number | null;
  cacheHit: boolean;
  /** How many values were bound. The values themselves are never stored. */
  bindingsCount: number | null;
  /** Historical details cannot be proven compatible with current row access. */
  detailsRestricted?: boolean;
  createdAt: string | null;
  /** Stable ErrorCodes value, derived server-side; doubles as an i18n key. */
  errorCode: string | null;
  /** unknown_column | permission_denied | syntax_error | answer_too_large | timeout | null */
  errorHint: string | null;
  dataSource: QueryRunSubject | null;
  user: { ulid: string; name: string } | null;
  widget: QueryRunSubject | null;
}

export interface QueryRunDetail extends QueryRun {
  /** The executed statement — null when the caller may not read it. */
  statement: string | null;
  /** The raw driver message, gated exactly like the statement. */
  error: string | null;
  dashboardId: number | null;
  datasetId: number | null;
  /** The run came from an embed/public token rather than a studio session. */
  embedded: boolean;
}

export interface QueryRunListResult {
  runs: QueryRun[];
  meta: { page: number; perPage: number; total: number };
}

export interface QueryRunFilters {
  dataSource?: string | null;
  user?: string | null;
  status?: 'ok' | 'error' | null;
  source?: string | null;
  search?: string;
  minMs?: number | null;
  maxMs?: number | null;
  from?: string | null;
  to?: string | null;
  sort?: QueryRunSort;
  perPage?: number;
  page?: number;
}

export interface QueryStatsDay {
  date: string;
  runs: number;
  failed: number;
  avgMs: number | null;
}

export interface QueryStatsSource {
  ulid: string | null;
  name: string | null;
  engine: string | null;
  deleted: boolean;
  runs: number;
  failed: number;
  avgMs: number | null;
  maxMs: number | null;
}

export interface QueryRunStats {
  totals: {
    runs: number;
    failed: number;
    /** 0–1; the panel formats it as a percentage. */
    failureRate: number;
    avgMs: number | null;
    maxMs: number | null;
  };
  byDay: QueryStatsDay[];
  byDataSource: QueryStatsSource[];
  slowest: QueryRun[];
  days: number;
}
