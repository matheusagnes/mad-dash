/**
 * Settings › Metadados de tabelas — make a raw database presentable without
 * modelling it.
 *
 * Pick a connection, find a table, and rename its columns, hide the junk ones,
 * declare that `total_cents` is money and that `customer_id` should read as
 * `customers.name`. Everything applied here shows up in the data browser, the
 * table preview, the model builder's pickers and the titles X-ray generates.
 *
 * It lists only the connections that the person describes: all of them for
 * administrators and for the groups that take care of data, and one by one for
 * whoever decides who has access to it. The API enforces the same rule.
 *
 * ADVISORY. The panel says so out loud, because it is the fact that makes the
 * screen safe to use: hiding a column removes it from pickers and previews and
 * changes NOTHING about a widget that already queries it.
 */
import { AlertTriangle, Database, Eraser, Loader2, Search } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { useCurrentRole } from '@/features/organizations/queries';
import { debounce } from '@/lib/debounce';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useMetadataOrphans, useMetadataTables, usePruneOrphans } from '../queries';
import { useDescribedSources } from '../access';
import type { HiddenFilter, MetadataTableRow } from '../types';
import { TableMetadataEditor } from './TableMetadataEditor';

const FILTERS: HiddenFilter[] = ['all', 'visible', 'hidden'];

function TableRow({
  row,
  active,
  onSelect,
}: {
  row: MetadataTableRow;
  active: boolean;
  onSelect: () => void;
}) {
  const { t } = useTranslation('metadata');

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
          <span className="truncate text-sm font-medium">{row.displayName ?? row.name}</span>
          {row.hidden && <Badge variant="outline">{t('tables.hidden')}</Badge>}
        </span>
        <span className="truncate font-mono text-xs text-muted-foreground">{row.name}</span>
        <span className="text-xs text-muted-foreground">
          {t('tables.columns', { count: row.columnsCount })}
          {row.customizedColumns > 0 &&
            ` · ${t('tables.customized', { count: row.customizedColumns })}`}
        </span>
      </button>
    </li>
  );
}

export function MetadataPanel() {
  const { t } = useTranslation('metadata');
  const { isAdmin, isPending: rolePending } = useCurrentRole();
  const connections = useDescribedSources();
  const [picked, setPicked] = useState<string | null>(null);
  const [input, setInput] = useState('');
  const [term, setTerm] = useState('');
  const [filter, setFilter] = useState<HiddenFilter>('all');
  const [page, setPage] = useState(1);
  const [table, setTable] = useState<string | null>(null);

  const applyTerm = useMemo(
    () =>
      debounce((value: string) => {
        setTerm(value);
        setPage(1);
      }, 250),
    [],
  );
  useEffect(() => () => applyTerm.cancel(), [applyTerm]);

  // The default is DERIVED, not stored: the panel opens on the first
  // connection, and an explicit pick simply wins over it. Storing it in an
  // effect would render one frame with no connection and refetch afterwards.
  const ulid = picked ?? connections.data[0]?.ulid ?? '';

  const tables = useMetadataTables(ulid || undefined, { q: term, hidden: filter, page });
  const orphans = useMetadataOrphans(ulid || undefined);
  const prune = usePruneOrphans(ulid || undefined);

  if (rolePending) return null;

  const rows = tables.data?.tables ?? [];
  const meta = tables.data?.meta;
  const totalPages = meta ? Math.max(1, Math.ceil(meta.total / Math.max(1, meta.perPage))) : 1;
  const orphanCount = (orphans.data?.tables.length ?? 0) + (orphans.data?.columns.length ?? 0);

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold text-foreground">{t('title')}</h2>
        <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
      </header>

      <div className="flex flex-col gap-4 rounded-lg border border-border p-4">
        <p className="rounded-md bg-secondary/50 px-3 py-2 text-xs text-muted-foreground">
          {t('advisory')}
        </p>

        {connections.isPending && (
          <Skeleton className="h-9 w-full" data-testid="metadata-loading" />
        )}

        {connections.isSuccess && connections.data.length === 0 && (
          <p className="text-sm text-muted-foreground">
            {isAdmin ? (
              <>
                {t('connection.empty')}{' '}
                <Link to="/connections/new" className="underline">
                  {t('connection.emptyAction')}
                </Link>
              </>
            ) : (
              t('connection.none')
            )}
          </p>
        )}

        {connections.isSuccess && connections.data.length > 0 && (
          <>
            <label className="flex flex-col gap-1">
              <span className="text-xs font-medium text-foreground">{t('connection.label')}</span>
              <NativeSelect
                value={ulid}
                aria-label={t('connection.label')}
                onChange={(event) => {
                  setPicked(event.target.value);
                  setTable(null);
                  setPage(1);
                }}
              >
                {connections.data.map((connection) => (
                  <option key={connection.ulid} value={connection.ulid}>
                    {connection.name}
                  </option>
                ))}
              </NativeSelect>
            </label>

            {orphanCount > 0 && (
              <div
                role="status"
                className="flex flex-wrap items-center gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs"
              >
                <AlertTriangle aria-hidden className="h-4 w-4 shrink-0 text-amber-600" />
                <span className="flex-1 text-foreground">
                  {t('orphans.description', { count: orphanCount })}
                </span>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={prune.isPending}
                  onClick={() =>
                    prune.mutate(undefined, {
                      onSuccess: (result) =>
                        toast.success(
                          t('orphans.pruned', {
                            count: (result?.tables ?? 0) + (result?.columns ?? 0),
                          }),
                        ),
                    })
                  }
                >
                  {prune.isPending ? (
                    <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
                  ) : (
                    <Eraser aria-hidden className="h-4 w-4" />
                  )}
                  {t('orphans.prune')}
                </Button>
              </div>
            )}

            {orphanCount > 0 && (
              <ul className="flex flex-col gap-0.5 text-xs text-muted-foreground">
                {orphans.data?.tables.map((entry) => (
                  <li key={`t:${entry.table}`} className="font-mono">
                    {t('orphans.table', { table: entry.table })}
                  </li>
                ))}
                {orphans.data?.columns.map((entry) => (
                  <li key={`c:${entry.table}.${entry.column}`} className="font-mono">
                    {t('orphans.column', { table: entry.table, column: entry.column })}
                  </li>
                ))}
              </ul>
            )}

            <div className="grid gap-4 lg:grid-cols-[minmax(0,260px)_minmax(0,1fr)]">
              <div className="flex min-w-0 flex-col gap-2">
                <label className="relative">
                  <span className="sr-only">{t('tables.search')}</span>
                  <Search
                    aria-hidden
                    className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
                  />
                  <Input
                    value={input}
                    placeholder={t('tables.search')}
                    aria-label={t('tables.search')}
                    className="pl-9"
                    onChange={(event) => {
                      setInput(event.target.value);
                      applyTerm(event.target.value);
                    }}
                  />
                </label>

                <div className="flex flex-wrap gap-1">
                  {FILTERS.map((option) => (
                    <Button
                      key={option}
                      size="sm"
                      variant={filter === option ? 'secondary' : 'ghost'}
                      aria-pressed={filter === option}
                      onClick={() => {
                        setFilter(option);
                        setPage(1);
                      }}
                    >
                      {t(`tables.filter.${option}`)}
                    </Button>
                  ))}
                </div>

                {tables.isPending && <Skeleton className="h-40 w-full" />}

                {tables.isError && (
                  <p role="alert" className="text-sm text-destructive">
                    {t('tables.loadError')}
                  </p>
                )}

                {tables.isSuccess && rows.length === 0 && (
                  <p className="rounded-md border border-dashed border-border px-3 py-6 text-center text-sm text-muted-foreground">
                    {t('tables.empty')}
                  </p>
                )}

                {rows.length > 0 && (
                  <ul className="flex flex-col gap-0.5">
                    {rows.map((row) => (
                      <TableRow
                        key={row.name}
                        row={row}
                        active={row.name === table}
                        onSelect={() => setTable(row.name)}
                      />
                    ))}
                  </ul>
                )}

                {meta && meta.total > rows.length && (
                  <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={page <= 1}
                      onClick={() => setPage((value) => Math.max(1, value - 1))}
                    >
                      {t('tables.previous')}
                    </Button>
                    <span>{t('tables.page', { page, total: totalPages })}</span>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={page >= totalPages}
                      onClick={() => setPage((value) => value + 1)}
                    >
                      {t('tables.next')}
                    </Button>
                  </div>
                )}
              </div>

              <div className="min-w-0">
                {table === null ? (
                  <div className="flex h-full flex-col items-center justify-center gap-2 rounded-md border border-dashed border-border px-4 py-10 text-center">
                    <Database aria-hidden className="h-6 w-6 text-muted-foreground" />
                    <p className="text-sm text-muted-foreground">{t('pick')}</p>
                  </div>
                ) : (
                  <TableMetadataEditor key={`${ulid}:${table}`} ulid={ulid} table={table} />
                )}
              </div>
            </div>
          </>
        )}
      </div>
    </section>
  );
}
