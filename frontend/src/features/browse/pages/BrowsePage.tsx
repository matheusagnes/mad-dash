/**
 * /browse — "Explorar dados": every table of every connection the member may
 * see, searchable by table AND column name, one click from a preview and two
 * from a working dashboard.
 *
 * This is the onboarding path: a new workspace can go connection → table →
 * dashboard without building a model or a widget by hand first.
 *
 * The selected table lives in the URL (`?datasource=&table=`) rather than in
 * component state, so a preview is linkable and survives a reload — and query
 * parameters, not path segments, because table names legitimately contain
 * characters a path segment does not survive.
 *
 * Four states are first-class, not afterthoughts:
 *   loading      skeleton rows
 *   error        a retry
 *   empty        no connection at all → the link that fixes it
 *   cold cache   the connection exists but nothing is indexed yet → says so
 *                (no job is running: the sweep is six-hourly), with the live
 *                introspection one click away
 */
import { Cable, Database, Loader2, RefreshCw, Search, Table2 } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { debounce } from '@/lib/debounce';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { TableDetail } from '../components/TableDetail';
import { useBrowseDataSources, useBrowseTables, useSyncDataSource } from '../queries';
import { BROWSE_MIN_SEARCH, type BrowseTableRow } from '../types';

function TableRow({
  row,
  active,
  onSelect,
}: {
  row: BrowseTableRow;
  active: boolean;
  onSelect: () => void;
}) {
  const { t } = useTranslation('browse');
  const { t: tMeta } = useTranslation('metadata');

  return (
    <li>
      <button
        type="button"
        onClick={onSelect}
        aria-current={active ? 'true' : undefined}
        className={[
          'flex w-full flex-col gap-0.5 rounded-md px-3 py-2 text-left transition-colors',
          'hover:bg-accent hover:text-accent-foreground',
          active ? 'bg-accent text-accent-foreground' : '',
        ].join(' ')}
      >
        <span className="flex min-w-0 items-center gap-2">
          <Table2 aria-hidden className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          {/* An admin's display name wins in the list; the physical name moves
              to the sub-line so the table stays addressable. */}
          <span className={`truncate text-sm ${row.displayName ? '' : 'font-mono'}`}>
            {row.displayName ?? row.name}
          </span>
          {row.kind && (
            <Badge variant="outline" className="shrink-0">
              {tMeta(`kinds.${row.kind}`)}
            </Badge>
          )}
          {row.type === 'view' && (
            <Badge variant="outline" className="shrink-0">
              {t('table.view')}
            </Badge>
          )}
        </span>
        <span className="truncate pl-5 text-xs text-muted-foreground">
          {row.displayName ? `${row.name} · ` : ''}
          {row.dataSource.name}
          {row.columnsCount > 0 && ` · ${t('table.columns', { count: row.columnsCount })}`}
        </span>
        {row.matchedColumns.length > 0 && (
          <span className="truncate pl-5 text-xs text-muted-foreground">
            {t('search.matchedColumns', { columns: row.matchedColumns.join(', ') })}
          </span>
        )}
      </button>
    </li>
  );
}

export function BrowsePage() {
  const { t } = useTranslation('browse');
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const [searchParams, setSearchParams] = useSearchParams();

  const datasource = searchParams.get('datasource') ?? '';
  const table = searchParams.get('table') ?? '';
  const [input, setInput] = useState('');
  const [term, setTerm] = useState('');
  const [page, setPage] = useState(1);

  const applyTerm = useMemo(
    () =>
      debounce((value: string) => {
        setTerm(value);
        setPage(1);
      }, 250),
    [],
  );
  useEffect(() => () => applyTerm.cancel(), [applyTerm]);

  const sources = useBrowseDataSources();
  const sync = useSyncDataSource();
  const tables = useBrowseTables({ datasource: datasource || undefined, q: term, page });

  const select = (row: BrowseTableRow) => {
    const next = new URLSearchParams(searchParams);
    if (row.dataSource.ulid) next.set('datasource', row.dataSource.ulid);
    next.set('table', row.name);
    setSearchParams(next, { replace: true });
  };

  const filterBySource = (ulid: string) => {
    const next = new URLSearchParams(searchParams);
    if (ulid) next.set('datasource', ulid);
    else next.delete('datasource');
    next.delete('table');
    setSearchParams(next, { replace: true });
    setPage(1);
  };

  const address = datasource && table ? { datasource, table } : null;
  const rows = tables.data?.tables ?? [];
  const meta = tables.data?.meta;
  const totalPages = meta ? Math.max(1, Math.ceil(meta.total / Math.max(1, meta.perPage))) : 1;

  const allCold =
    sources.isSuccess &&
    sources.data.length > 0 &&
    sources.data.every((source) => source.cold) &&
    rows.length === 0;

  return (
    <div className="mx-auto flex max-w-7xl flex-col gap-5">
      <header className="flex flex-col gap-1">
        <h1 className="text-xl font-bold text-foreground">{t('title')}</h1>
        <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
      </header>

      {sources.isLoading && (
        <div className="flex flex-col gap-2" data-testid="browse-loading">
          <Skeleton className="h-9 w-full" />
          <Skeleton className="h-64 w-full" />
        </div>
      )}

      {sources.isError && (
        <EmptyState
          icon={Database}
          title={t('errorTitle')}
          description={t('errorDescription')}
          action={
            <Button variant="outline" onClick={() => void sources.refetch()}>
              {t('common:retry')}
            </Button>
          }
        />
      )}

      {sources.isSuccess && sources.data.length === 0 && (
        <EmptyState
          icon={Cable}
          title={t('empty.title')}
          description={canEdit ? t('empty.description') : t('connections:empty.viewerDescription')}
          action={
            canEdit && (
              <Button asChild>
                <Link to="/connections/new">{t('empty.action')}</Link>
              </Button>
            )
          }
        />
      )}

      {sources.isSuccess && sources.data.length > 0 && (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <label className="relative min-w-56 flex-1">
              <span className="sr-only">{t('search.label')}</span>
              <Search
                aria-hidden
                className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
              />
              <Input
                value={input}
                onChange={(event) => {
                  setInput(event.target.value);
                  applyTerm(event.target.value);
                }}
                placeholder={t('search.placeholder')}
                className="pl-9"
              />
            </label>

            <div className="flex flex-wrap items-center gap-1">
              <Button
                variant={datasource === '' ? 'secondary' : 'ghost'}
                size="sm"
                onClick={() => filterBySource('')}
              >
                {t('filters.all')}
              </Button>
              {sources.data.map((source) => (
                <Button
                  key={source.ulid}
                  variant={datasource === source.ulid ? 'secondary' : 'ghost'}
                  size="sm"
                  onClick={() => filterBySource(source.ulid)}
                >
                  {source.name}
                  {source.cold && (
                    <Badge variant="outline" className="ml-1">
                      {t('cold.badge')}
                    </Badge>
                  )}
                </Button>
              ))}
            </div>
          </div>

          {allCold && (
            /* Honest cold state: nothing is running unless the user just
               pressed the button, so the empty state says "not synced yet"
               and offers the sync — a permanent spinner over an idle backend
               was the single most confusing screen in first-run. */
            <EmptyState
              icon={sync.isPending ? Loader2 : RefreshCw}
              title={t('cold.title')}
              description={sync.isPending ? t('cold.syncing') : t('cold.description')}
              action={
                <Button
                  disabled={sync.isPending}
                  onClick={() => {
                    const target = datasource || sources.data[0]?.ulid;
                    if (target) sync.mutate(target);
                  }}
                >
                  {sync.isPending && <Loader2 className="h-4 w-4 animate-spin" />}
                  {t('cold.action')}
                </Button>
              }
            />
          )}

          {!allCold && (
            <div className="grid gap-5 lg:grid-cols-[minmax(0,320px)_minmax(0,1fr)]">
              <div className="flex min-w-0 flex-col gap-2">
                {tables.isLoading && (
                  <div className="flex flex-col gap-2" data-testid="tables-loading">
                    {Array.from({ length: 6 }, (_, i) => (
                      <Skeleton key={i} className="h-12 w-full" />
                    ))}
                  </div>
                )}

                {tables.isError && (
                  <Button variant="outline" onClick={() => void tables.refetch()}>
                    {t('common:retry')}
                  </Button>
                )}

                {tables.isSuccess && rows.length === 0 && (
                  <p className="rounded-md border border-dashed border-border px-3 py-6 text-center text-sm text-muted-foreground">
                    {term.length >= BROWSE_MIN_SEARCH ? t('search.noResults') : t('noTables')}
                  </p>
                )}

                {rows.length > 0 && (
                  <ul className="flex flex-col gap-0.5">
                    {rows.map((row) => (
                      <TableRow
                        key={`${row.dataSource.ulid}:${row.name}`}
                        row={row}
                        active={row.dataSource.ulid === datasource && row.name === table}
                        onSelect={() => select(row)}
                      />
                    ))}
                  </ul>
                )}

                {meta && meta.total > rows.length && (
                  <div className="flex items-center justify-between gap-2 pt-1 text-xs text-muted-foreground">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={page <= 1}
                      onClick={() => setPage((value) => Math.max(1, value - 1))}
                    >
                      {t('pagination.previous')}
                    </Button>
                    <span>{t('pagination.page', { page, total: totalPages })}</span>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={page >= totalPages}
                      onClick={() => setPage((value) => value + 1)}
                    >
                      {t('pagination.next')}
                    </Button>
                  </div>
                )}
              </div>

              <div className="min-w-0">
                {address ? (
                  <TableDetail key={`${address.datasource}:${address.table}`} address={address} />
                ) : (
                  <EmptyState
                    icon={Table2}
                    title={t('pick.title')}
                    description={t('pick.description')}
                  />
                )}
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}
