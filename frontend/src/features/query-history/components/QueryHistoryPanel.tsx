/**
 * "Histórico" — the SQL editors' query history, now served by the API.
 *
 * WHY A FETCH PER ROW. A list row carries no statement (the server never even
 * selects the column on that path), so picking one fetches
 * `/query-runs/{id}` and inserts what comes back. That is the SQL rule made
 * visible in the UI: the text exists in exactly one response, addressed to the
 * person who ran it.
 *
 * Tab scratch entries, if present, are read from sessionStorage. Unowned
 * legacy localStorage history is not imported: it may belong to another
 * person using the same browser. Current query runs remain server-owned.
 *
 * Restoring REPLACES the editor content, so it is confirmed whenever the
 * editor holds anything at all — `dirty` alone would miss text that was typed
 * and never run, which is exactly the work worth protecting. Inserting at the
 * caret needs no confirmation: it adds, it does not discard.
 */
import { useMemo, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { AlertCircle, Database, History, Loader2, TextCursorInput, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { relativeTime } from '@/features/dashboards/lib/time';
import {
  clearSqlHistory,
  readSqlHistory,
  type SqlHistoryEntry,
} from '@/features/widgets/lib/sql-history';
import { debounce } from '@/lib/debounce';
import { ApiError } from '@/lib/http';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { queryHistoryApi } from '../api';
import { useQueryRuns } from '../queries';

/** Editor runs only — renders, pings and introspections are not "my queries". */
const EDITOR_SOURCE = 'preview';
const PAGE_SIZE = 20;

interface Props {
  /** Replaces the editor text with the restored statement. */
  onRestore: (sql: string) => void;
  /** Optional: pastes at the caret instead of replacing. */
  onInsert?: (sql: string) => void;
  /** The editor holds work a restore would throw away — confirm first. */
  dirty: boolean;
  /** Narrows the history to one connector when the editor has one picked. */
  dataSourceUlid?: string | null;
}

export function QueryHistoryPanel({ onRestore, onInsert, dirty, dataSourceUlid = null }: Props) {
  const { t, i18n } = useTranslation('queryHistory');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');

  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [searchInput, setSearchInput] = useState('');
  const [applySearch] = useState(() => debounce((value: string) => setSearch(value), 300));

  // Read once per open: two builder tabs must not show each other's stale copy.
  const [legacy, setLegacy] = useState<SqlHistoryEntry[]>([]);
  const [pending, setPending] = useState<{ sql: string } | null>(null);

  const query = useQueryRuns(
    {
      source: EDITOR_SOURCE,
      perPage: PAGE_SIZE,
      ...(dataSourceUlid ? { dataSource: dataSourceUlid } : {}),
      ...(search ? { search } : {}),
    },
    open,
  );

  const fetchStatement = useMutation({
    mutationFn: (id: number) => queryHistoryApi.detail(id),
  });

  const runs = query.isSuccess && !query.isFetching ? query.data.runs : [];

  const legacyMatches = useMemo(
    () =>
      search === ''
        ? legacy
        : legacy.filter((entry) => entry.sql.toLowerCase().includes(search.toLowerCase())),
    [legacy, search],
  );

  const handleOpenChange = (next: boolean) => {
    if (next) setLegacy(readSqlHistory());
    setOpen(next);
  };

  /** Replace-the-editor path: confirmed whenever there is work on screen. */
  const restore = (sql: string) => {
    setOpen(false);
    if (dirty) {
      setPending({ sql });
      return;
    }
    onRestore(sql);
  };

  const withStatement = (id: number, apply: (sql: string) => void) => {
    fetchStatement.mutate(id, {
      onSuccess: (detail) => {
        if (detail.statement === null || detail.statement === '') {
          toast.error(t('unavailable'));
          return;
        }
        apply(detail.statement);
      },
      onError: (error) =>
        toast.error(
          error instanceof ApiError
            ? tErrors(error.code, { defaultValue: tErrors('http.unexpected') })
            : tErrors('http.unexpected'),
        ),
    });
  };

  return (
    <>
      <Popover open={open} onOpenChange={handleOpenChange}>
        <PopoverTrigger asChild>
          <Button type="button" variant="outline" size="sm">
            <History aria-hidden className="h-4 w-4" />
            {t('button')}
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-[calc(100vw-2rem)] max-w-[26rem] p-0">
          <div className="flex flex-col">
            <div className="flex flex-col gap-2 border-b border-border px-3 py-2">
              <p className="text-xs font-medium text-muted-foreground">{t('title')}</p>
              <Input
                value={searchInput}
                onChange={(event) => {
                  setSearchInput(event.target.value);
                  applySearch(event.target.value);
                }}
                placeholder={t('searchPlaceholder')}
                aria-label={t('search')}
                className="h-8"
              />
            </div>

            <div className="max-h-80 overflow-y-auto p-1">
              {(query.isPending || query.isFetching) && open && (
                <div className="flex flex-col gap-2 p-2" aria-hidden>
                  <Skeleton className="h-10 w-full" />
                  <Skeleton className="h-10 w-full" />
                </div>
              )}

              {query.isError && (
                <p role="alert" className="px-2 py-3 text-xs text-destructive">
                  {query.error instanceof ApiError
                    ? tErrors(query.error.code, { defaultValue: tErrors('http.unexpected') })
                    : tErrors('http.unexpected')}
                </p>
              )}

              {query.isSuccess && !query.isFetching && runs.length === 0 && legacyMatches.length === 0 && (
                <p className="px-2 py-3 text-xs text-muted-foreground">
                  {search === '' ? t('empty') : t('noResults')}
                </p>
              )}

              {runs.length > 0 && (
                <>
                  {runs.some((run) => run.detailsRestricted) && (
                    <p role="status" className="px-2 py-3 text-xs text-muted-foreground">
                      {t('detailsRestricted')}
                    </p>
                  )}
                  <ul>
                    {runs.map((run) => (
                      <li key={run.id} className="flex items-start gap-1">
                        <button
                          type="button"
                          onClick={() => withStatement(run.id, restore)}
                          disabled={run.detailsRestricted}
                          title={t(run.detailsRestricted ? 'detailsRestricted' : 'restore')}
                          className="min-w-0 flex-1 rounded-md px-2 py-1.5 text-left hover:bg-accent disabled:cursor-default"
                        >
                          <span className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                            <span>{relativeTime(run.createdAt, i18n.language)}</span>
                            <span className="flex items-center gap-2">
                              {run.status === 'error' ? (
                                <span className="flex items-center gap-1 text-destructive">
                                  <AlertCircle aria-hidden className="h-3 w-3" />
                                  {t('failed')}
                                </span>
                              ) : (
                                <span>
                                  {run.rowCount === null ? '—' : t('rows', { count: run.rowCount })}
                                </span>
                              )}
                              {run.execMs !== null && <span>{t('ms', { ms: run.execMs })}</span>}
                            </span>
                          </span>
                          <span className="mt-0.5 flex items-center gap-1 truncate text-xs text-foreground">
                            <Database
                              aria-hidden
                              className="h-3 w-3 shrink-0 text-muted-foreground"
                            />
                            {run.dataSource?.name ?? t('unknownSource')}
                          </span>
                        </button>

                        {onInsert !== undefined && (
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="mt-1 h-7 w-7 shrink-0"
                            aria-label={t('insert')}
                            disabled={run.detailsRestricted}
                            onClick={() =>
                              withStatement(run.id, (sql) => {
                                setOpen(false);
                                onInsert(sql);
                              })
                            }
                          >
                            {/* The spinner belongs to the row being fetched, not
                              to every row: one mutation serves the whole list. */}
                            {fetchStatement.isPending && fetchStatement.variables === run.id ? (
                              <Loader2 aria-hidden className="h-3.5 w-3.5 animate-spin" />
                            ) : (
                              <TextCursorInput aria-hidden className="h-3.5 w-3.5" />
                            )}
                          </Button>
                        )}
                      </li>
                    ))}
                  </ul>
                </>
              )}

              {legacyMatches.length > 0 && (
                <div className="mt-1 border-t border-border pt-1">
                  <p className="px-2 py-1 text-[11px] font-medium text-muted-foreground">
                    {t('legacy.title')}
                  </p>
                  <ul>
                    {legacyMatches.map((entry) => (
                      <li key={entry.hash}>
                        <button
                          type="button"
                          onClick={() => restore(entry.sql)}
                          title={t('restore')}
                          className="w-full rounded-md px-2 py-1.5 text-left hover:bg-accent"
                        >
                          <span className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                            <span>{relativeTime(entry.ranAt, i18n.language)}</span>
                            <span>{t('rows', { count: entry.rowCount })}</span>
                          </span>
                          <span className="mt-0.5 block truncate font-mono text-xs text-foreground">
                            {entry.sql.trim().replace(/\s+/g, ' ')}
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                  <div className="p-1">
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="w-full"
                      onClick={() => {
                        clearSqlHistory();
                        setLegacy([]);
                      }}
                    >
                      <Trash2 aria-hidden className="h-4 w-4" />
                      {t('legacy.clear')}
                    </Button>
                  </div>
                </div>
              )}
            </div>

            <p className="border-t border-border px-3 py-2 text-[11px] text-muted-foreground">
              {t('footnote')}
            </p>
          </div>
        </PopoverContent>
      </Popover>

      <AlertDialog
        open={pending !== null}
        onOpenChange={(next) => {
          if (!next) setPending(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('confirm.title')}</AlertDialogTitle>
            <AlertDialogDescription>{t('confirm.description')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (pending !== null) onRestore(pending.sql);
                setPending(null);
              }}
            >
              {t('confirm.action')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
