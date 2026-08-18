/**
 * Settings › Uso — what the organization actually looks at.
 *
 * ADMIN ONLY, and the gate is a hard `return null` rather than a disabled
 * state: "who opened which dashboard, and when" is management information, so
 * an editor should not even learn that the section exists. The server refuses
 * the endpoint the same way (`org.role:admin`), and the query stays disabled
 * until the role is known so a viewer never fires a guaranteed 403.
 *
 * The period toggle is part of the query key, so the three windows are three
 * cache entries — switching back to one already seen is instant.
 *
 * Deleted dashboards keep their row. The API reports `deleted: true` and the
 * real name; the "(excluído)" marker is appended HERE so it lands in the
 * reader's own language instead of being frozen into the payload.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { EmptyState } from '@/shared/ui/empty-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';
import { useUsageSummary } from '../queries';
import {
  USAGE_CHANNELS,
  USAGE_PERIODS,
  type UsageCacheHealth,
  type UsagePeriod,
} from '../types';
import { UsageBars } from './UsageBars';

export function UsagePanel() {
  const { t, i18n } = useTranslation('settings');
  const { t: tErrors } = useTranslation('errors');
  const { isAdmin } = useCurrentRole();
  const [days, setDays] = useState<UsagePeriod>(30);
  const query = useUsageSummary(days, isAdmin);

  if (!isAdmin) {
    return null;
  }

  const summary = query.data;

  const formatDateTime = (value: string | null) =>
    value === null
      ? '—'
      : new Date(value).toLocaleDateString(i18n.language, {
          day: '2-digit',
          month: 'short',
          year: 'numeric',
        });

  const dashboardLabel = (name: string | null, deleted: boolean) => {
    const base = name ?? t('usage.dashboards.unknown');
    return deleted ? `${base} ${t('usage.dashboards.deleted')}` : base;
  };

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-foreground">{t('usage.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('usage.subtitle')}</p>
        </div>

        <Select value={String(days)} onValueChange={(next) => setDays(Number(next) as UsagePeriod)}>
          <SelectTrigger className="h-9 w-44" aria-label={t('usage.period.label')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {USAGE_PERIODS.map((period) => (
              <SelectItem key={period} value={String(period)}>
                {t('usage.period.days', { days: period })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </header>

      {query.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {tErrors(query.error instanceof ApiError ? query.error.code : 'http.unexpected', {
            defaultValue: tErrors('http.unexpected'),
          })}
        </p>
      ) : query.isPending || summary === undefined ? (
        <div className="flex flex-col gap-3">
          <Skeleton className="h-20 w-full" />
          <Skeleton className="h-32 w-full" />
        </div>
      ) : (
        <>
          <dl className="grid gap-3 sm:grid-cols-3">
            <Tile label={t('usage.tiles.views')} value={summary.totals.dashboardViews} />
            <Tile label={t('usage.tiles.renders')} value={summary.totals.widgetRenders} />
            <Tile label={t('usage.tiles.activeUsers')} value={summary.totals.activeUsers} />
          </dl>

          {/* The server zero-fills the window, so an empty series only
              happens if capture is off — no point framing nothing. */}
          {summary.byDay.length > 0 && (
            <div className="rounded-lg border border-border p-4">
              <UsageBars days={summary.byDay} />
            </div>
          )}

          {/* Channel chips: always all three, even at zero — a missing chip
              would read as "we do not track that", which is not true. */}
          <ul className="flex flex-wrap gap-2">
            {USAGE_CHANNELS.map((channel) => (
              <li
                key={channel}
                className="flex items-center gap-2 rounded-full border border-border px-3 py-1 text-xs"
              >
                <span className="text-muted-foreground">{t(`usage.channels.${channel}`)}</span>
                <span className="font-semibold text-foreground">{summary.channels[channel]}</span>
              </li>
            ))}
          </ul>

          <div className="flex flex-col gap-2">
            <h3 className="text-sm font-medium text-foreground">{t('usage.dashboards.title')}</h3>
            {summary.topDashboards.length === 0 ? (
              <EmptyState title={t('usage.dashboards.empty')} />
            ) : (
              <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
                {summary.topDashboards.map((dashboard, index) => (
                  <li
                    key={dashboard.ulid ?? `gone-${index}`}
                    className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5"
                  >
                    <div className="min-w-0">
                      {/* A removed dashboard has nowhere to link to. */}
                      {dashboard.ulid !== null && !dashboard.deleted ? (
                        <Link
                          to={`/dashboards/${dashboard.ulid}`}
                          className="truncate text-sm font-medium text-foreground hover:underline"
                        >
                          {dashboard.name}
                        </Link>
                      ) : (
                        <span className="truncate text-sm font-medium text-muted-foreground">
                          {dashboardLabel(dashboard.name, dashboard.deleted)}
                        </span>
                      )}
                      <p className="truncate text-xs text-muted-foreground">
                        {t('usage.dashboards.lastViewed', {
                          date: formatDateTime(dashboard.lastViewedAt),
                        })}
                      </p>
                    </div>
                    <span className="shrink-0 text-sm tabular-nums text-foreground">
                      {t('usage.viewCount', { views: dashboard.views })}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-sm font-medium text-foreground">{t('usage.users.title')}</h3>
            {summary.topUsers.length === 0 ? (
              <EmptyState title={t('usage.users.empty')} />
            ) : (
              <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
                {summary.topUsers.map((user, index) => (
                  <li
                    key={user.ulid ?? `gone-${index}`}
                    className="flex items-center justify-between gap-3 px-4 py-2.5"
                  >
                    <span className="truncate text-sm text-foreground">
                      {user.name ?? t('usage.users.unknown')}
                    </span>
                    <span className="shrink-0 text-sm tabular-nums text-foreground">
                      {t('usage.viewCount', { views: user.views })}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>

          <CacheHealthList rows={summary.cacheHealth} />

          <p className="text-xs text-muted-foreground">{t('usage.footnote')}</p>
        </>
      )}
    </section>
  );
}

/**
 * Cache health per dashboard — hit rate and average cell render time.
 *
 * This is where a caching policy stops being a setting and becomes a number:
 * a dashboard at 8% hit rate and 900ms per cell is the one whose policy needs
 * changing, and it says so without anyone having to read a log.
 *
 * The copy lives in the `cache` namespace, next to the policy UI it explains,
 * rather than under `settings.usage` — same feature, one vocabulary.
 */
function CacheHealthList({ rows }: { rows: UsageCacheHealth[] }) {
  const { t } = useTranslation('cache');

  return (
    <div className="flex flex-col gap-2">
      <div>
        <h3 className="text-sm font-medium text-foreground">{t('health.title')}</h3>
        <p className="text-xs text-muted-foreground">{t('health.subtitle')}</p>
      </div>

      {rows.length === 0 ? (
        <EmptyState title={t('health.empty')} />
      ) : (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {rows.map((row, index) => (
            <li
              key={row.ulid ?? `gone-${index}`}
              className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5"
            >
              <div className="min-w-0">
                {row.ulid !== null && !row.deleted ? (
                  <Link
                    to={`/dashboards/${row.ulid}`}
                    className="truncate text-sm font-medium text-foreground hover:underline"
                  >
                    {row.name}
                  </Link>
                ) : (
                  <span className="truncate text-sm font-medium text-muted-foreground">
                    {row.name ?? t('health.unknown')}
                  </span>
                )}
                <p className="truncate text-xs text-muted-foreground">
                  {t('health.renders', { hits: row.hits, misses: row.misses })}
                </p>
              </div>
              <div className="flex shrink-0 items-center gap-4 text-sm tabular-nums">
                <span className="text-foreground">
                  {t('health.hitRate', { percent: Math.round(row.hitRate * 100) })}
                </span>
                <span className="text-muted-foreground">
                  {t('health.avgRender', { ms: row.avgRenderMs })}
                </span>
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** One stat tile. `<dt>/<dd>` so the number is announced with its label. */
function Tile({ label, value }: { label: string; value: number }) {
  return (
    <div className="flex flex-col gap-1 rounded-lg border border-border p-4">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-2xl font-semibold tabular-nums text-foreground">{value}</dd>
    </div>
  );
}
