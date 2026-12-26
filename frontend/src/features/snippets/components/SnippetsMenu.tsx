/**
 * "Snippets" dropdown for the SQL editor toolbars (widget builder and sql-mode
 * model builder).
 *
 * Clicking a row INSERTS its body at the caret — it never replaces the
 * statement, because a snippet is a fragment (a WHERE clause, a join, a CTE),
 * not a query. Saving goes the other way: the current editor SELECTION seeds a
 * new snippet, which is why the save action is disabled until there is one.
 *
 * The whole library is fetched once (only while the popover is open) and
 * filtered in the browser: it is org-shared authoring material measured in
 * dozens, so a keystroke-per-request search would be slower than free.
 */
import { useMemo, useState } from 'react';
import { Loader2, Pencil, Plus, Scissors, Search, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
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
import { TrashNotice } from '@/features/trash/components/TrashNotice';
import { Button } from '@/shared/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { toast } from '@/shared/ui/sonner';
import { useDeleteSnippet, useSnippets } from '../queries';
import type { SnippetParam, SqlSnippet } from '../types';
import { SnippetDialog } from './SnippetDialog';
import { SnippetNames } from './SnippetNames';

interface Props {
  /** Pastes the snippet body at the editor caret. */
  onInsert: (sql: string) => void;
  /** Current editor selection — '' disables "save selection as snippet". */
  getSelection: () => string;
  /** The connection of the query, which has the tables that a snippet may ask for. */
  dataSourceUlid?: string | null;
  /** Declares what the snippet leaves to be given a value. */
  onValues?: (params: SnippetParam[]) => void;
}

export function SnippetsMenu({ onInsert, getSelection, dataSourceUlid = null, onValues }: Props) {
  const { t } = useTranslation('sql');
  const { t: tCommon } = useTranslation('common');
  const { t: tHelp } = useTranslation('help');

  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState('');
  // The snippet being edited, `'new'` while saving a selection, null = closed.
  const [editing, setEditing] = useState<SqlSnippet | 'new' | null>(null);
  const [pendingDelete, setPendingDelete] = useState<SqlSnippet | null>(null);
  const [selection, setSelection] = useState('');
  const [naming, setNaming] = useState<SqlSnippet | null>(null);

  const query = useSnippets('', open);
  const deleteMutation = useDeleteSnippet();

  const snippets = useMemo(() => {
    const list = query.data ?? [];
    const needle = filter.trim().toLowerCase();
    if (needle === '') return list;
    return list.filter(
      (snippet) =>
        snippet.name.toLowerCase().includes(needle) ||
        (snippet.description ?? '').toLowerCase().includes(needle),
    );
  }, [query.data, filter]);

  // The selection is read when the popover OPENS: Radix moves focus into the
  // panel, and Monaco reports an empty selection once it has lost focus.
  const handleOpenChange = (next: boolean) => {
    if (next) setSelection(getSelection().trim());
    setOpen(next);
  };

  const put = (sql: string, values: SnippetParam[]) => {
    onInsert(sql);
    if (values.length > 0) onValues?.(values);
    setNaming(null);
  };
  const insert = (snippet: SqlSnippet) => {
    setOpen(false);
    if (snippet.params.every((param) => param.kind === 'value')) put(snippet.sql, snippet.params);
    else if (dataSourceUlid === null) toast.error(t('snippets.names.noConnection'));
    else setNaming(snippet);
  };

  const confirmDelete = () => {
    if (pendingDelete === null) return;
    deleteMutation.mutate(pendingDelete.ulid, {
      onSuccess: () => toast.success(t('snippets.removed')),
      onError: () => toast.error(t('snippets.failed')),
    });
    setPendingDelete(null);
  };

  return (
    <>
      <Popover open={open} onOpenChange={handleOpenChange}>
        <PopoverTrigger asChild>
          <Button type="button" variant="outline" size="sm">
            <Scissors aria-hidden className="h-4 w-4" />
            {t('snippets.button')}
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-80 p-0">
          <div className="flex flex-col">
            <div className="border-b border-border p-2">
              <div className="flex h-8 items-center gap-2 rounded-md border border-input bg-background px-2">
                <Search aria-hidden className="h-3.5 w-3.5 text-muted-foreground" />
                <input
                  value={filter}
                  onChange={(event) => setFilter(event.target.value)}
                  placeholder={t('snippets.search')}
                  aria-label={t('snippets.search')}
                  className="h-full flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
                />
              </div>
            </div>

            <div className="max-h-64 overflow-y-auto p-1">
              {query.isPending && (
                <p className="flex items-center gap-2 px-2 py-3 text-xs text-muted-foreground">
                  <Loader2 aria-hidden className="h-3.5 w-3.5 animate-spin" />
                  {tCommon('loading')}
                </p>
              )}
              {query.isError && (
                <p role="alert" className="px-2 py-3 text-xs text-destructive">
                  {t('snippets.loadFailed')}
                </p>
              )}
              {query.isSuccess && snippets.length === 0 && (
                <div className="px-2 py-3">
                  <p className="text-xs text-muted-foreground">
                    {filter.trim() === '' ? t('snippets.empty') : t('snippets.noResults')}
                  </p>
                  {/* A never-used feature has to explain itself the first
                      time someone opens it, not the tenth. */}
                  {filter.trim() === '' && (
                    <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                      {tHelp('empty.snippets.hint')}
                    </p>
                  )}
                </div>
              )}

              <ul>
                {snippets.map((snippet) => (
                  <li
                    key={snippet.ulid}
                    className="group flex items-center gap-1 rounded-md hover:bg-accent"
                  >
                    <button
                      type="button"
                      onClick={() => insert(snippet)}
                      aria-label={t('snippets.insert', { name: snippet.name })}
                      className="min-w-0 flex-1 px-2 py-1.5 text-left"
                    >
                      <span className="block truncate text-sm text-foreground">{snippet.name}</span>
                      {(snippet.description || snippet.collection) && (
                        <span className="block truncate text-xs text-muted-foreground">
                          {[snippet.collection?.name, snippet.description]
                            .filter(Boolean)
                            .join(' · ')}
                        </span>
                      )}
                    </button>
                    {snippet.canEdit !== false && (
                      <>
                        <button
                          type="button"
                          onClick={() => setEditing(snippet)}
                          aria-label={t('snippets.rename', { name: snippet.name })}
                          className="grid h-6 w-6 shrink-0 place-items-center rounded text-muted-foreground hover:text-foreground"
                        >
                          <Pencil aria-hidden className="h-3.5 w-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => setPendingDelete(snippet)}
                          aria-label={t('snippets.remove', { name: snippet.name })}
                          className="mr-1 grid h-6 w-6 shrink-0 place-items-center rounded text-muted-foreground hover:text-destructive"
                        >
                          <Trash2 aria-hidden className="h-3.5 w-3.5" />
                        </button>
                      </>
                    )}
                  </li>
                ))}
              </ul>
            </div>

            <div className="border-t border-border p-2">
              <Button
                type="button"
                variant="secondary"
                size="sm"
                className="w-full"
                disabled={selection === ''}
                title={selection === '' ? t('snippets.saveHint') : undefined}
                onClick={() => {
                  setEditing('new');
                  setOpen(false);
                }}
              >
                <Plus aria-hidden className="h-4 w-4" />
                {t('snippets.save')}
              </Button>
              {selection === '' && (
                <p className="mt-1 text-center text-[11px] text-muted-foreground">
                  {t('snippets.saveHint')}
                </p>
              )}
            </div>
          </div>
        </PopoverContent>
      </Popover>

      {naming !== null && dataSourceUlid !== null && (
        <SnippetNames
          snippet={naming}
          dataSourceUlid={dataSourceUlid}
          onWritten={put}
          onClose={() => setNaming(null)}
        />
      )}

      {editing !== null && (
        <SnippetDialog
          open
          onOpenChange={(next) => {
            if (!next) setEditing(null);
          }}
          snippet={editing === 'new' ? null : editing}
          initialSql={selection}
        />
      )}

      <AlertDialog
        open={pendingDelete !== null}
        onOpenChange={(next) => {
          if (!next) setPendingDelete(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('snippets.deleteConfirm.title')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('snippets.deleteConfirm.description', { name: pendingDelete?.name ?? '' })}
            </AlertDialogDescription>
            <TrashNotice />
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={confirmDelete}>{tCommon('delete')}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
