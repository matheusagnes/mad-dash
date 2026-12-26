/**
 * Schema explorer for one datasource: tables/views (with row counts) that
 * lazily expand into columns (PK/FK icons, type, nullable). Header shows the
 * cache meta line ("cached schema · synced 2 hours ago", exact instant in the
 * title) and a refresh button that bypasses the server cache (?refresh=1).
 */
import {
  ChevronRight,
  Eye,
  KeyRound,
  Link2,
  Loader2,
  RefreshCw,
  Search,
  Sparkles,
  Table2,
} from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useInsightActions } from '@/features/assistant/insights';
import { columnLabel, tableLabel } from '@/features/metadata/lib/labels';
import { useMetadataMap } from '@/features/metadata/queries';
import type { MetadataMap } from '@/features/metadata/types';
import { relativeTime } from '@/features/dashboards/lib/time';
import { ApiError, errorKey } from '@/lib/http';
import { cn } from '@/lib/cn';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { useDatasourceSchema, useRefreshSchema } from '../queries';
import type { SchemaColumn, SchemaTable } from '../types';

function ColumnRow({
  column,
  table,
  metadata,
}: {
  column: SchemaColumn;
  table: string;
  metadata: Pick<MetadataMap, 'tables' | 'columns'> | undefined;
}) {
  const { t } = useTranslation('connections');
  const label = columnLabel(metadata, table, column.name);
  return (
    <li className="flex items-center gap-2 px-2 py-1 text-xs">
      {column.isPrimary ? (
        <KeyRound aria-hidden className="h-3 w-3 shrink-0 text-amber-500" />
      ) : column.isForeign ? (
        <Link2 aria-hidden className="h-3 w-3 shrink-0 text-sky-500" />
      ) : (
        <span aria-hidden className="w-3 shrink-0" />
      )}
      <span
        className="truncate text-foreground"
        title={
          [
            label === column.name ? null : column.name,
            column.references ? `→ ${column.references.table}.${column.references.column}` : null,
          ]
            .filter(Boolean)
            .join(' ') || undefined
        }
      >
        {label}
      </span>
      {column.allowNull && (
        <Badge variant="outline" className="px-1 py-0 font-mono text-[9px] text-muted-foreground">
          {t('schemaTree.nullable')}
        </Badge>
      )}
      <span className="ml-auto shrink-0 font-mono text-[10px] text-muted-foreground">
        {column.type}
      </span>
    </li>
  );
}

function TableRow({
  table,
  datasource,
  metadata,
  allowInsights,
}: {
  table: SchemaTable;
  datasource: { ulid: string; name: string };
  metadata: Pick<MetadataMap, 'tables' | 'columns'> | undefined;
  allowInsights: boolean;
}) {
  const { t, i18n } = useTranslation('connections');
  const { t: tAssistant } = useTranslation('assistant');
  const [expanded, setExpanded] = useState(false);
  const insights = useInsightActions();

  return (
    <li>
      <div className="group flex items-center gap-1 rounded-md hover:bg-accent">
        <button
          type="button"
          onClick={() => setExpanded((open) => !open)}
          aria-expanded={expanded}
          className="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left text-sm"
        >
          <ChevronRight
            aria-hidden
            className={cn(
              'h-3.5 w-3.5 shrink-0 text-muted-foreground transition-transform',
              expanded && 'rotate-90',
            )}
          />
          {table.type === 'view' ? (
            <Eye aria-hidden className="h-3.5 w-3.5 shrink-0 text-sky-500" />
          ) : (
            <Table2 aria-hidden className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          )}
          {/* Table metadata is advisory presentation: the tree reads the
              admin's display name, the physical name stays in the title. */}
          <span
            className="truncate text-foreground"
            title={tableLabel(metadata, table.name) === table.name ? undefined : table.name}
          >
            {tableLabel(metadata, table.name)}
          </span>
          {table.rowCount !== null && (
            <span className="ml-auto shrink-0 text-xs text-muted-foreground">
              {t('schemaTree.rows', {
                n: new Intl.NumberFormat(i18n.language).format(table.rowCount),
              })}
            </span>
          )}
        </button>
        {/* "Analisar esta tabela": the assistant models the table first when
            nothing covers it yet, then builds the insight dashboard. */}
        {allowInsights && (
          <button
            type="button"
            disabled={insights.busy}
            aria-label={tAssistant('insights.tableOn', { name: table.name })}
            title={insights.busy ? tAssistant('insights.busy') : tAssistant('insights.table')}
            onClick={() =>
              insights.analyzeTable({
                name: table.name,
                datasourceUlid: datasource.ulid,
                datasourceName: datasource.name,
              })
            }
            className="mr-1 grid h-6 w-6 shrink-0 place-items-center rounded text-muted-foreground hover:text-foreground disabled:opacity-50"
          >
            <Sparkles aria-hidden className="h-3.5 w-3.5" />
          </button>
        )}
      </div>
      {expanded && (
        <ul className="ml-4 border-l border-border pl-2">
          {table.columns.map((column) => (
            <ColumnRow key={column.name} column={column} table={table.name} metadata={metadata} />
          ))}
        </ul>
      )}
    </li>
  );
}

export function SchemaTree({
  ulid,
  name = '',
  allowInsights = true,
}: {
  ulid: string;
  name?: string;
  allowInsights?: boolean;
}) {
  const { t, i18n } = useTranslation('connections');
  const { t: tErrors } = useTranslation('errors');
  const [filter, setFilter] = useState('');

  const query = useDatasourceSchema(ulid);
  const refresh = useRefreshSchema(ulid);
  // One request for the whole connection; a failure leaves the tree showing
  // physical names rather than an error.
  const metadata = useMetadataMap(ulid).data?.map;

  const tables = useMemo(() => {
    const list = query.data?.schema.tables ?? [];
    const needle = filter.trim().toLowerCase();
    if (!needle) return list;
    return list.filter(
      (table) =>
        table.name.toLowerCase().includes(needle) ||
        table.columns.some((column) => column.name.toLowerCase().includes(needle)),
    );
  }, [query.data, filter]);

  // "synced 2 hours ago" reads faster than a timestamp when the only question
  // is "is this stale?". `syncedAt` is the current spelling; `introspectedAt`
  // is the legacy alias older servers still send alone. The absolute instant
  // stays reachable as the title, for when precision does matter.
  const meta = query.data?.meta;
  const syncedAt = meta?.syncedAt ?? meta?.introspectedAt ?? null;
  const metaLine = syncedAt
    ? t(meta?.cached ? 'schemaTree.cachedSynced' : 'schemaTree.synced', {
        ago: relativeTime(syncedAt, i18n.language),
      })
    : null;
  const syncedAtLabel = syncedAt
    ? new Intl.DateTimeFormat(i18n.language, {
        dateStyle: 'short',
        timeStyle: 'short',
      }).format(new Date(syncedAt))
    : undefined;

  const error = query.error ?? refresh.error;
  const errorMessage = error
    ? error instanceof ApiError
      ? tErrors(errorKey(error), { defaultValue: tErrors('http.unexpected') })
      : tErrors('http.unexpected')
    : null;

  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-sm font-semibold text-foreground">{t('schema')}</h2>
          {metaLine && (
            <p className="text-xs text-muted-foreground" title={syncedAtLabel}>
              {metaLine}
              {meta && ` · ${t('schemaTree.tables', { n: meta.tablesCount })}`}
            </p>
          )}
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={refresh.isPending || query.isPending}
          onClick={() => refresh.mutate()}
        >
          {refresh.isPending ? (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          ) : (
            <RefreshCw aria-hidden className="h-4 w-4" />
          )}
          {refresh.isPending ? t('schemaTree.refreshing') : t('refreshSchema')}
        </Button>
      </div>

      <div className="flex h-9 items-center gap-2 rounded-md border border-input bg-background px-3">
        <Search aria-hidden className="h-4 w-4 text-muted-foreground" />
        <input
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
          placeholder={t('schemaTree.filter')}
          aria-label={t('schemaTree.filter')}
          className="h-full flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
        />
      </div>

      {query.isPending && (
        <div className="flex flex-col gap-2" aria-hidden>
          <Skeleton className="h-8 w-full" />
          <Skeleton className="h-8 w-full" />
          <Skeleton className="h-8 w-2/3" />
        </div>
      )}

      {errorMessage && !query.isPending && (
        <p
          role="alert"
          className="rounded-md bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400"
        >
          {errorMessage}
        </p>
      )}

      {query.isSuccess && tables.length === 0 && (
        <p className="px-2 py-4 text-sm text-muted-foreground">{t('schemaTree.empty')}</p>
      )}

      {tables.length > 0 && (
        <ul className="rounded-md border border-border p-1">
          {tables.map((table) => (
            <TableRow
              key={table.name}
              table={table}
              datasource={{ ulid, name: name === '' ? ulid : name }}
              metadata={metadata}
              allowInsights={allowInsights}
            />
          ))}
        </ul>
      )}
    </section>
  );
}
