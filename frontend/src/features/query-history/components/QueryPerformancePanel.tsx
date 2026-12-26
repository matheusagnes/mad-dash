/**
 * Settings › Desempenho — how the organization's queries are actually behaving.
 *
 * ADMIN ONLY, and the gate is a hard `return null` rather than a disabled
 * state, exactly like the usage panel it sits next to: "which of everyone's
 * queries are slow, and which are failing" is operational information about
 * other people's work. The server refuses the endpoint the same way
 * (`org.role:admin`) and the query stays disabled until the role is known, so
 * a viewer never fires a guaranteed 403.
 *
 * Three questions, in the order an operator asks them: is anything failing
 * (totals + the by-day chart), which connector is the problem (the per-source
 * table), and which exact query is slow (the slowest list — every row opens
 * the audited run, statement included, because that is where the fix starts).
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { EmptyState } from '@/shared/ui/empty-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';
import { useQueryRunStats } from '../queries';
import { QUERY_STATS_PERIODS, type QueryStatsPeriod } from '../types';
import { QueryFailureBars } from './QueryFailureBars';
import { QueryRunDetailDialog } from './QueryRunDetailDialog';

export function QueryPerformancePanel() {
  const { t, i18n } = useTranslation('queryHistory');
  const { t: tErrors } = useTranslation('errors');
  const { can } = useCurrentRole();
  const allowed = can('monitoring');
  const [days, setDays] = useState<QueryStatsPeriod>(7);
  const [openRun, setOpenRun] = useState<number | null>(null);
  const query = useQueryRunStats(days, allowed);

  if (!allowed) {
    return null;
  }

  const stats = query.data;
  const percent = (value: number) =>
    new Intl.NumberFormat(i18n.language, { style: 'percent', maximumFractionDigits: 1 }).format(
      value,
    );

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-foreground">{t('stats.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('stats.subtitle')}</p>
        </div>

        <Select
          value={String(days)}
          onValueChange={(next) => setDays(Number(next) as QueryStatsPeriod)}
        >
          <SelectTrigger className="h-9 w-44" aria-label={t('stats.period')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {QUERY_STATS_PERIODS.map((period) => (
              <SelectItem key={period} value={String(period)}>
                {t('stats.periodDays', { days: period })}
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
      ) : query.isPending || stats === undefined ? (
        <div className="flex flex-col gap-3">
          <Skeleton className="h-20 w-full" />
          <Skeleton className="h-32 w-full" />
        </div>
      ) : (
        <>
          <dl className="grid gap-3 sm:grid-cols-4">
            <Tile label={t('stats.tiles.runs')} value={String(stats.totals.runs)} />
            <Tile
              label={t('stats.tiles.failureRate')}
              value={percent(stats.totals.failureRate)}
              tone={stats.totals.failureRate > 0.05 ? 'bad' : 'neutral'}
            />
            <Tile
              label={t('stats.tiles.avgMs')}
              value={stats.totals.avgMs === null ? '—' : t('ms', { ms: stats.totals.avgMs })}
            />
            <Tile
              label={t('stats.tiles.maxMs')}
              value={stats.totals.maxMs === null ? '—' : t('ms', { ms: stats.totals.maxMs })}
            />
          </dl>

          {stats.totals.runs === 0 ? (
            <EmptyState title={t('stats.empty.title')} description={t('stats.empty.description')} />
          ) : (
            <>
              <div className="rounded-lg border border-border p-4">
                <QueryFailureBars days={stats.byDay} />
              </div>

              <div className="flex flex-col gap-2">
                <h3 id="performance-by-source" className="text-sm font-medium text-foreground">
                  {t('stats.bySource')}
                </h3>
                <div
                  role="region"
                  aria-labelledby="performance-by-source"
                  tabIndex={0}
                  className="overflow-x-auto rounded-lg border border-border"
                >
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b border-border text-left text-xs text-muted-foreground">
                        <th scope="col" className="px-4 py-2 font-medium">
                          {t('stats.columns.source')}
                        </th>
                        <th scope="col" className="px-4 py-2 text-right font-medium">
                          {t('stats.columns.runs')}
                        </th>
                        <th scope="col" className="px-4 py-2 text-right font-medium">
                          {t('stats.columns.failed')}
                        </th>
                        <th scope="col" className="px-4 py-2 text-right font-medium">
                          {t('stats.columns.avgMs')}
                        </th>
                        <th scope="col" className="px-4 py-2 text-right font-medium">
                          {t('stats.columns.maxMs')}
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {stats.byDataSource.map((source, index) => (
                        <tr
                          key={source.ulid ?? `gone-${index}`}
                          className="border-b border-border last:border-0"
                        >
                          <td className="px-4 py-2">
                            <span className="text-foreground">
                              {source.name ?? t('unknownSource')}
                            </span>
                            {source.deleted && (
                              <Badge variant="outline" className="ml-2">
                                {t('stats.deleted')}
                              </Badge>
                            )}
                          </td>
                          <td className="px-4 py-2 text-right tabular-nums">{source.runs}</td>
                          <td className="px-4 py-2 text-right tabular-nums">{source.failed}</td>
                          <td className="px-4 py-2 text-right tabular-nums">
                            {source.avgMs === null ? '—' : t('ms', { ms: source.avgMs })}
                          </td>
                          <td className="px-4 py-2 text-right tabular-nums">
                            {source.maxMs === null ? '—' : t('ms', { ms: source.maxMs })}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>

              <div className="flex flex-col gap-2">
                <h3 className="text-sm font-medium text-foreground">{t('stats.slowest')}</h3>
                {stats.slowest.length === 0 ? (
                  <EmptyState title={t('stats.empty.slowest')} />
                ) : (
                  <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
                    {stats.slowest.map((run) => (
                      <li key={run.id}>
                        <button
                          type="button"
                          onClick={() => setOpenRun(run.id)}
                          className="flex w-full flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-left hover:bg-accent"
                        >
                          <span className="min-w-0">
                            <span className="block truncate text-sm text-foreground">
                              {run.dataSource?.name ?? t('unknownSource')}
                              {run.widget?.name != null && ` · ${run.widget.name}`}
                            </span>
                            <span className="block truncate text-xs text-muted-foreground">
                              {t('stats.runBy', {
                                user: run.user?.name ?? t('detail.anonymous'),
                                source: t(`sources.${run.source}`, run.source),
                              })}
                            </span>
                          </span>
                          <span className="shrink-0 text-sm tabular-nums text-foreground">
                            {run.execMs === null ? '—' : t('ms', { ms: run.execMs })}
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </>
          )}

          <p className="text-xs text-muted-foreground">{t('stats.footnote')}</p>
        </>
      )}

      <QueryRunDetailDialog runId={openRun} onClose={() => setOpenRun(null)} />
    </section>
  );
}

/** One stat tile. `<dt>/<dd>` so the number is announced with its label. */
function Tile({
  label,
  value,
  tone = 'neutral',
}: {
  label: string;
  value: string;
  tone?: 'neutral' | 'bad';
}) {
  return (
    <div className="flex flex-col gap-1 rounded-lg border border-border p-4">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd
        className={
          tone === 'bad'
            ? 'text-2xl font-semibold tabular-nums text-destructive'
            : 'text-2xl font-semibold tabular-nums text-foreground'
        }
      >
        {value}
      </dd>
    </div>
  );
}
