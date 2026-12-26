/**
 * Connection card for the list grid: engine badge (per-engine color), live
 * status dot (online | offline | unknown), target line (host:port/database or
 * the sqlite file path), read-only/SSH markers and the last-checked stamp.
 * The whole card links to the detail page, which selects reading or editing
 * from the current member's role.
 *
 * A restricted connector carries a lock next to its name. Only someone who may
 * see the connector ever receives the row, so the lock reads as "not everyone
 * here can see this", never as "you cannot".
 */
import { Database, Lock } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { cn } from '@/lib/cn';
import { Badge } from '@/shared/ui/badge';
import { Card, CardContent, CardHeader } from '@/shared/ui/card';
import { DEFAULT_PORTS } from '../schemas';
import type { DataSource, DataSourceStatus } from '../types';

const ENGINE_BADGE_CLASSES: Record<DataSource['engine'], string> = {
  mysql: 'border-transparent bg-amber-500/15 text-amber-700 dark:text-amber-400',
  pgsql: 'border-transparent bg-sky-500/15 text-sky-700 dark:text-sky-400',
  sqlite: 'border-transparent bg-emerald-500/15 text-emerald-700 dark:text-emerald-400',
  sqlsrv: 'border-transparent bg-red-500/15 text-red-700 dark:text-red-400',
  clickhouse: 'border-transparent bg-violet-500/15 text-violet-700 dark:text-violet-400',
  bigquery: 'border-transparent bg-blue-500/15 text-blue-700 dark:text-blue-400',
  snowflake: 'border-transparent bg-cyan-500/15 text-cyan-700 dark:text-cyan-400',
  oracle: 'border-transparent bg-rose-500/15 text-rose-700 dark:text-rose-400',
  firebird: 'border-transparent bg-orange-500/15 text-orange-700 dark:text-orange-400',
  redshift: 'border-transparent bg-indigo-500/15 text-indigo-700 dark:text-indigo-400',
  trino: 'border-transparent bg-pink-500/15 text-pink-700 dark:text-pink-400',
  athena: 'border-transparent bg-violet-500/15 text-violet-700 dark:text-violet-400',
  databricks: 'border-transparent bg-red-500/15 text-red-700 dark:text-red-400',
  spark: 'border-transparent bg-amber-500/15 text-amber-700 dark:text-amber-400',
  mongodb: 'border-transparent bg-lime-500/15 text-lime-700 dark:text-lime-400',
  motherduck: 'border-transparent bg-yellow-500/15 text-yellow-700 dark:text-yellow-400',
  druid: 'border-transparent bg-cyan-500/15 text-cyan-700 dark:text-cyan-400',
  vertica: 'border-transparent bg-blue-500/15 text-blue-700 dark:text-blue-400',
  sybase: 'border-transparent bg-indigo-500/15 text-indigo-700 dark:text-indigo-400',
  lake: 'border-transparent bg-teal-500/15 text-teal-700 dark:text-teal-400',
};

const STATUS_DOT_CLASSES: Record<DataSourceStatus, string> = {
  online: 'bg-emerald-500',
  offline: 'bg-red-500',
  unknown: 'bg-muted-foreground/40',
};

function targetLine(dataSource: DataSource): string {
  if (dataSource.engine === 'sqlite' || dataSource.engine === 'lake') return dataSource.database;
  // The cloud warehouses have no host:port — BigQuery is one global API keyed
  // by project, and Snowflake derives its endpoint from the account id — so the
  // line shows what actually identifies them.
  if (dataSource.engine === 'bigquery') {
    const project = dataSource.options?.project_id;
    return project ? `${String(project)}.${dataSource.database}` : dataSource.database;
  }
  if (dataSource.engine === 'snowflake') {
    const schema = dataSource.options?.schema;
    return `${dataSource.host ?? '—'}/${dataSource.database}${schema ? `.${String(schema)}` : ''}`;
  }
  const port = dataSource.port ?? DEFAULT_PORTS[dataSource.engine];
  return `${dataSource.host ?? '—'}:${port ?? ''}/${dataSource.database}`;
}

export function ConnectionCard({ dataSource }: { dataSource: DataSource }) {
  const { t, i18n } = useTranslation('connections');

  const status: DataSourceStatus = STATUS_DOT_CLASSES[dataSource.status]
    ? dataSource.status
    : 'unknown';

  const lastChecked = dataSource.lastCheckedAt
    ? t('card.lastChecked', {
        date: new Intl.DateTimeFormat(i18n.language, {
          dateStyle: 'short',
          timeStyle: 'short',
        }).format(new Date(dataSource.lastCheckedAt)),
      })
    : t('card.neverChecked');

  // `min-w-0` on the card root is load-bearing: a grid item's default
  // `min-width: auto` resolves to its MIN-CONTENT width, and the target line
  // below is `truncate` (white-space: nowrap), whose min-content width is the
  // whole sqlite file path. Without it the card grew to ~590px inside a 358px
  // column and pushed the /connections grid 214px past a phone viewport.
  return (
    <Link
      to={`/connections/${dataSource.ulid}`}
      className="group block min-w-0 rounded-lg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
    >
      <Card className="h-full transition-colors group-hover:border-primary/40">
        <CardHeader className="flex-row items-center gap-3 space-y-0 pb-3">
          <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-secondary text-muted-foreground">
            <Database className="h-4 w-4" />
          </span>
          <div className="min-w-0 flex-1">
            <p className="flex items-center gap-1.5 truncate text-sm font-semibold text-foreground">
              <span className="truncate">{dataSource.name}</span>
              {dataSource.restricted && (
                <Lock
                  role="img"
                  aria-label={t('card.restricted')}
                  className="h-3.5 w-3.5 shrink-0 text-muted-foreground"
                />
              )}
            </p>
            <div className="mt-1 flex items-center gap-2">
              <Badge variant="outline" className={ENGINE_BADGE_CLASSES[dataSource.engine]}>
                {t(`engines.${dataSource.engine}`)}
              </Badge>
              {dataSource.serverVersion && (
                <span className="min-w-0 truncate text-xs text-muted-foreground">
                  {dataSource.serverVersion}
                </span>
              )}
            </div>
          </div>
          <span
            aria-hidden
            title={t(`status.${status}`)}
            className={cn('h-2.5 w-2.5 shrink-0 rounded-full', STATUS_DOT_CLASSES[status])}
          />
          <span className="sr-only">{t(`status.${status}`)}</span>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          <p
            title={targetLine(dataSource) ?? undefined}
            className="truncate rounded-md bg-secondary/60 px-2.5 py-1.5 font-mono text-xs text-muted-foreground"
          >
            {dataSource.engine === 'lake' ? t('card.lake') : targetLine(dataSource)}
          </p>
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            {dataSource.mode === 'ssh' && (
              <Badge variant="secondary" className="px-1.5 py-0 font-mono text-[10px]">
                {t('card.ssh')}
              </Badge>
            )}
            {dataSource.readOnly && (
              <Badge variant="secondary" className="px-1.5 py-0 font-mono text-[10px]">
                {t('card.readOnly')}
              </Badge>
            )}
            {/* min-w-0 so the stamp shortens instead of widening the row. */}
            <span className="ml-auto min-w-0 truncate">{lastChecked}</span>
          </div>
        </CardContent>
      </Card>
    </Link>
  );
}
