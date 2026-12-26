import { useState } from 'react';
import { Link } from 'react-router';
import { useTranslation } from 'react-i18next';
import { RefreshCw } from 'lucide-react';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { useDataAccessInventory, type DataAccessInventory } from '../inventory';
import { ProtectionDialog } from './ProtectionDialog';
import { ProtectionStatus } from './ProtectionStatus';
import { RowPolicyEditor } from './RowPolicyEditor';

/** Whether only administrators read it, because nobody decided about it as it is now. */
const waits = (data: DataAccessInventory, source: DataAccessInventory['connections'][number]) =>
  data.enforced && (source.review === 'unreviewed' || source.review === 'stale');

/** What reads each connection, the rules of who reads what, and turning them on. */
export function DataAccessInventoryPanel() {
  const { t, i18n } = useTranslation('settings');
  const { t: tCommon } = useTranslation('common');
  const query = useDataAccessInventory();
  const [search, setSearch] = useState('');
  const [editing, setEditing] = useState<string | null>(null);
  const [protecting, setProtecting] = useState<string | null>(null);
  const data = query.data;
  const chosen = data?.connections.find((source) => source.ulid === protecting);
  const term = search.trim().toLocaleLowerCase();
  const connections =
    data?.connections.filter((source) =>
      [
        source.name,
        source.engine,
        ...source.models.flatMap((model) => [model.name, ...model.tables]),
        ...source.analyses.map((analysis) => analysis.name),
        ...source.publications.flatMap((pub) => [pub.name, ...pub.tables]),
      ].some((value) => value.toLocaleLowerCase().includes(term)),
    ) ?? [];

  return (
    <div className="min-w-0 space-y-4">
      <p className="max-w-3xl text-sm text-muted-foreground">{t('dataAccess.description')}</p>
      <div className="flex flex-wrap items-center gap-3">
        <Input
          className="min-w-0 flex-1 basis-64"
          aria-label={t('dataAccess.search')}
          placeholder={t('dataAccess.search')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
        <Button variant="outline" disabled={query.isFetching} onClick={() => void query.refetch()}>
          <RefreshCw className="h-4 w-4" aria-hidden="true" />
          {t('dataAccess.refresh')}
        </Button>
      </div>
      {query.isPending && <Skeleton className="h-36" />}
      {query.isError && (
        <p role="alert" className="text-sm text-destructive">
          {t('dataAccess.error')}
        </p>
      )}
      {data && (
        <>
          <p className="text-xs text-muted-foreground" role="status">
            {t('dataAccess.updated', {
              date: new Date(data.generatedAt).toLocaleString(i18n.language),
              count: data.connections.length,
            })}
          </p>
          <ProtectionStatus data={data} />
          {(data.publicationIssues.length > 0 || data.unavailableDestinations > 0) && (
            <section
              className="space-y-2 rounded-lg border border-amber-500/40 p-4"
              aria-label={t('dataAccess.issues')}
            >
              <h3 className="font-medium">{t('dataAccess.issues')}</h3>
              {data.publicationIssues.map((issue, index) => (
                <p key={index} className="break-words text-sm">
                  <Link
                    className="underline underline-offset-2"
                    to={`/dashboards/${issue.dashboardUlid}/versions`}
                  >
                    {issue.name}
                  </Link>
                  {' — '}
                  {t(`dataAccess.issue.${issue.reason}`)}
                  {issue.version !== null &&
                    ` · ${t('dataAccess.version', { version: issue.version })}`}
                </p>
              ))}
              {data.unavailableDestinations > 0 && (
                <p className="text-sm">
                  {t('dataAccess.unavailable', { count: data.unavailableDestinations })}
                </p>
              )}
            </section>
          )}
          {connections.length === 0 && (
            <p className="py-8 text-center text-sm text-muted-foreground">
              {t(data.connections.length === 0 ? 'dataAccess.empty' : 'dataAccess.noMatches')}
            </p>
          )}
          {connections.map((source) => (
            <article key={source.ulid} className="min-w-0 space-y-3 rounded-lg border p-4">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="min-w-0">
                  <h3 className="break-words font-semibold">
                    <Link
                      className="underline underline-offset-4"
                      to={`/connections/${source.ulid}`}
                    >
                      {source.name}
                    </Link>
                  </h3>
                  <p className="mt-1 text-xs text-muted-foreground">
                    {source.engine} ·{' '}
                    {t(
                      source.resourceRestricted
                        ? 'dataAccess.resourceRestricted'
                        : 'dataAccess.resourceOpen',
                    )}
                  </p>
                </div>
                <span className="rounded-md bg-secondary px-2 py-1 text-xs">
                  {t(`dataAccess.review.${source.review}`)}
                </span>
              </div>
              {source.managedStorage && (
                <p className="text-sm text-muted-foreground">{t('dataAccess.managed')}</p>
              )}
              {waits(data, source) && (
                <p className="rounded-md bg-amber-500/10 p-3 text-sm">
                  {t(source.review === 'stale' ? 'protection.changed' : 'protection.waiting')}
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                <Button variant="outline" size="sm" onClick={() => setEditing(source.ulid)}>
                  {t('rowPolicy.configure')}
                </Button>
                <Button variant="outline" size="sm" onClick={() => setProtecting(source.ulid)}>
                  {t('protection.action')}
                </Button>
              </div>
              <p className="text-sm text-muted-foreground">
                {[
                  t('dataAccess.summary.models', { count: source.models.length }),
                  t('dataAccess.summary.analyses', { count: source.analyses.length }),
                  t('dataAccess.summary.publications', { count: source.publications.length }),
                ].join(' · ')}
              </p>
              <details className="rounded-md border p-3">
                <summary className="cursor-pointer text-sm font-medium">
                  {t('dataAccess.dependencies')}
                </summary>
                <div className="mt-3 space-y-4">
                  <section aria-label={t('dataAccess.models')}>
                    <h4 className="text-xs font-semibold">{t('dataAccess.models')}</h4>
                    {source.models.length === 0 && (
                      <p className="mt-1 text-xs text-muted-foreground">{t('dataAccess.none')}</p>
                    )}
                    <ul className="mt-1 space-y-2">
                      {source.models.map((model) => (
                        <li key={model.ulid} className="break-words text-sm">
                          <Link
                            className="underline underline-offset-2"
                            to={`/models/${model.ulid}`}
                          >
                            {model.name}
                          </Link>
                          <p className="mt-0.5 text-xs text-muted-foreground">
                            {model.unreadable
                              ? tCommon('unreadable')
                              : model.sqlBased
                                ? t('dataAccess.sqlBlocked')
                                : model.tables.join(', ') || t('dataAccess.noTables')}
                          </p>
                        </li>
                      ))}
                    </ul>
                  </section>
                  <section aria-label={t('dataAccess.analyses')}>
                    <h4 className="text-xs font-semibold">{t('dataAccess.analyses')}</h4>
                    {source.analyses.length === 0 && (
                      <p className="mt-1 text-xs text-muted-foreground">{t('dataAccess.none')}</p>
                    )}
                    <ul className="mt-1 space-y-2">
                      {source.analyses.map((analysis) => (
                        <li key={analysis.ulid} className="break-words text-sm">
                          <Link
                            className="underline underline-offset-2"
                            to={`/widgets/${analysis.ulid}`}
                          >
                            {analysis.name}
                          </Link>
                          {analysis.kind === 'sql' && (
                            <p className="mt-0.5 text-xs text-muted-foreground">
                              {t('dataAccess.sqlBlocked')}
                            </p>
                          )}
                        </li>
                      ))}
                    </ul>
                  </section>
                  <section aria-label={t('dataAccess.publications')}>
                    <h4 className="text-xs font-semibold">{t('dataAccess.publications')}</h4>
                    <p className="mt-1 text-xs text-muted-foreground">
                      {t('dataAccess.publicationHint')}
                    </p>
                    {source.publications.length === 0 && (
                      <p className="mt-1 text-xs text-muted-foreground">{t('dataAccess.none')}</p>
                    )}
                    <ul className="mt-2 space-y-3">
                      {source.publications.map((pub) => (
                        <li
                          key={`${pub.dashboardUlid}-${pub.version}`}
                          className="break-words text-sm"
                        >
                          <Link
                            className="underline underline-offset-2"
                            to={`/dashboards/${pub.dashboardUlid}/versions`}
                          >
                            {pub.name}
                          </Link>
                          {' · '}
                          {t('dataAccess.version', { version: pub.version })}
                          {' · '}
                          {t(pub.current ? 'dataAccess.current' : 'dataAccess.pinned')}
                          <p className="mt-1 text-xs text-muted-foreground">
                            {[
                              t('dataAccess.destinations.links', { count: pub.publicLinks }),
                              t('dataAccess.destinations.embeds', { count: pub.embedTokens }),
                              t('dataAccess.destinations.subscriptions', {
                                count: pub.subscriptions,
                              }),
                            ].join(' · ')}
                          </p>
                          {pub.tables.length > 0 && (
                            <p className="text-xs text-muted-foreground">
                              {t('dataAccess.tables', { tables: pub.tables.join(', ') })}
                            </p>
                          )}
                          {pub.sqlAnalyses > 0 && (
                            <p className="text-xs text-muted-foreground">
                              {t('dataAccess.publishedSql', { count: pub.sqlAnalyses })}
                            </p>
                          )}
                          {pub.incomplete && (
                            <p className="text-xs text-amber-700 dark:text-amber-400">
                              {t('dataAccess.issue.missing_dependency')}
                            </p>
                          )}
                        </li>
                      ))}
                    </ul>
                  </section>
                </div>
              </details>
            </article>
          ))}
        </>
      )}
      {editing && <RowPolicyEditor source={editing} onClose={() => setEditing(null)} />}
      {data && chosen && (
        <ProtectionDialog
          source={chosen}
          others={data.connections.filter(
            (other) => other !== chosen && ['unreviewed', 'stale'].includes(other.review),
          )}
          onClose={() => setProtecting(null)}
        />
      )}
    </div>
  );
}
