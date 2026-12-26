/**
 * Frontend mirror of the organization settings contract:
 * - CurrentOrganization = GET /organizations/current
 * - OrganizationPayload = PATCH /organizations/current body
 *
 * `timezone` is an IANA identifier (e.g. "America/Sao_Paulo") or null. Null is
 * a MEANINGFUL value, not "unchanged": it clears the zone and turns date
 * bucketing back into raw (UTC) grouping, so the payload type keeps it
 * distinct from an absent key.
 */

import type { Brand } from '@/shared/look';

export interface CurrentOrganization {
  ulid: string;
  name: string;
  slug: string;
  planCode: string | null;
  timezone: string | null;
  /**
   * The language this workspace PUBLISHES in ('pt-BR' | 'en' | 'es'), or null
   * when nobody chose one. It is not the studio language — every member reads
   * the studio in their own — it is the language a public link and an embedded
   * iframe fall back to instead of the VISITOR's browser, because a published
   * dashboard is an artifact with an author.
   */
  locale: string | null;
  /** The colors of the charts, absent while they are the ones of the product. */
  palette?: string[];
  /** Absent when nobody chose anything. */
  brand?: Brand;
  createdAt: string | null;
}

export interface OrganizationPayload {
  name?: string;
  timezone?: string | null;
  /** The dashboard that everybody begins with. null is the usual home. */
  homeDashboardUlid?: string | null;
  /** null CLEARS it (published pages go back to the reader's browser). */
  locale?: string | null;
  /** null goes back to the ones of the product. */
  palette?: string[] | null;
}

/**
 * Cache policies — the frontend mirror of models.CachePolicy.
 *
 * A policy is `{mode, ttlS, schedule?}` and lives at three levels
 * (organization, data source, dashboard) on top of the per-widget TTL. NULL at
 * a level means INHERIT and is deliberately different from `{mode: 'off'}`,
 * which means "this level says: do not cache" — the UI must offer both.
 *
 * `source` on the EFFECTIVE policy names the level the decision came from. It
 * is what the inherited-from badge renders: inheritance you cannot see is a
 * support ticket generator.
 */
export const CACHE_MODES = ['off', 'ttl', 'scheduled'] as const;
export type CacheMode = (typeof CACHE_MODES)[number];

export const CACHE_SOURCES = [
  'widget',
  'dashboard',
  'datasource',
  'organization',
  'default',
] as const;
export type CacheSource = (typeof CACHE_SOURCES)[number];

export const CACHE_SCHEDULE_KINDS = ['daily', 'weekly', 'monthly'] as const;
export type CacheScheduleKind = (typeof CACHE_SCHEDULE_KINDS)[number];

export interface CacheSchedule {
  kind: CacheScheduleKind;
  hour: number;
  /** Only meaningful for `weekly` (0 = Sunday); null otherwise. */
  weekday: number | null;
  /** Only meaningful for `monthly` (1-28, clamped server-side); null otherwise. */
  monthday: number | null;
  timezone: string;
}

export interface CachePolicy {
  mode: CacheMode;
  ttlS: number;
  schedule: CacheSchedule | null;
  source: CacheSource;
}

/** GET response at every level: this level's own policy plus what applies. */
export interface CachePolicyState {
  policy: CachePolicy | null;
  effective: CachePolicy;
  /** Dashboards only — when the warm-up last ran. */
  warmedAt?: string | null;
}

/** PUT body. `policy: null` clears the level back to inherit. */
export interface CachePolicyPayload {
  policy: {
    mode: CacheMode;
    ttlS?: number;
    schedule?: CacheSchedule | null;
  } | null;
}

/** POST /cache/dashboards/{ulid}/warm — the counts the button reports back. */
export interface WarmResult {
  widgets: number;
  warmed: number;
  failed: number;
  skipped: number;
  durationMs: number;
  warmedAt: string | null;
}

/**
 * Models as code — the frontend mirror of App\Services\Semantic\Code\ModelPlan.
 *
 * The plan describes changes by NAME only ("the fields net_total and margin
 * changed"), never by value: the values live in the diff of the YAML file the
 * reviewer is already reading, and keeping them out of this payload is what
 * lets a model's base SELECT stay on the server where it belongs.
 */
export const MODEL_PLAN_STATUSES = [
  'created',
  'updated',
  'unchanged',
  'conflict',
  'removed',
  'unmanaged',
] as const;
export type ModelPlanStatus = (typeof MODEL_PLAN_STATUSES)[number];

export interface ModelPlanChange {
  /** `fields`, `metrics`, `tables`, `joins`, `params`, `statement`, … */
  section: string;
  added?: string[];
  removed?: string[];
  changed?: string[];
}

export interface ModelPlanEntry {
  status: ModelPlanStatus;
  /** The model slug — its identity in every environment. */
  model: string;
  name: string;
  file?: string;
  changes?: ModelPlanChange[];
  /** Present on `conflict`; `code` is the usual `errors:<code>` i18n key. */
  error?: { code: string; message: string; details?: Record<string, unknown> };
}

export interface ModelPlanWarning {
  code: string;
  message: string;
}

export interface ModelPlan {
  prune: boolean;
  counts: Record<ModelPlanStatus, number>;
  conflicts: number;
  entries: ModelPlanEntry[];
  warnings: ModelPlanWarning[];
  /** Only on the apply response. */
  applied?: boolean;
}
