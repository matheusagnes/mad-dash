/**
 * Frontend mirror of the usage analytics contract
 * (App\Http\Controllers\Api\V1\UsageController):
 *
 *   GET /api/v1/usage/summary?days=30   — admin only (org.role:admin)
 *
 * Everything is a rollup: there is no event-level endpoint, and there is no
 * write endpoint at all — capture happens implicitly on the render and view
 * paths, server-side.
 */

/** The three periods the settings panel offers. */
export const USAGE_PERIODS = [7, 30, 90] as const;
export type UsagePeriod = (typeof USAGE_PERIODS)[number];

/** The read channels a usage event can arrive on, in reporting order. */
export const USAGE_CHANNELS = ['studio', 'embed', 'public'] as const;
export type UsageChannel = (typeof USAGE_CHANNELS)[number];

export interface UsageTotals {
  dashboardViews: number;
  widgetRenders: number;
  /** Distinct signed-in people; the anonymous channels carry no user. */
  activeUsers: number;
}

/** One column of the by-day chart. `date` is YYYY-MM-DD, always present. */
export interface UsageDay {
  date: string;
  views: number;
  renders: number;
}

/**
 * `name` and `ulid` are null once the dashboard has been purged outright —
 * usage rows outlive their subject. `deleted` covers both that and the
 * soft-deleted case; the label is rendered here rather than by the API,
 * because the API never emits UI copy in one particular language.
 */
export interface UsageDashboard {
  ulid: string | null;
  name: string | null;
  views: number;
  lastViewedAt: string | null;
  deleted: boolean;
}

export interface UsageUser {
  ulid: string | null;
  name: string | null;
  views: number;
}

/**
 * Cache health for one dashboard over the window.
 *
 * `hitRate` is a fraction in [0, 1] and `avgRenderMs` is derived server-side
 * from the stored sum and count — the client never divides raw counters,
 * because the server is the one that knows which renders were counted.
 * `deleted` behaves exactly like it does on UsageDashboard: the counters
 * outlive their dashboard, and the label is rendered in the reader's language.
 */
export interface UsageCacheHealth {
  ulid: string | null;
  name: string | null;
  hits: number;
  misses: number;
  hitRate: number;
  avgRenderMs: number;
  deleted: boolean;
}

export interface UsageSummary {
  totals: UsageTotals;
  byDay: UsageDay[];
  topDashboards: UsageDashboard[];
  topUsers: UsageUser[];
  channels: Record<UsageChannel, number>;
  cacheHealth: UsageCacheHealth[];
}
