/**
 * /connections/sent: the tables that came from spreadsheets, what uses each one, and deleting them.
 * What uses a table is told before it is deleted, because it cannot come back.
 */
import { FileSpreadsheet, Upload } from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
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
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { CsvUploadDialog } from '../components/CsvUploadDialog';
import { useRemoveTable, useSentTables } from '../queries';
import type { SentTable } from '../types';

type Sending = { table: string; mode: 'replace' | 'append' } | 'new' | null;

export function SentTablesPage() {
  const { t } = useTranslation(['connections', 'common']);
  const { t: tErrors } = useTranslation('errors');
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const tables = useSentTables();
  const remove = useRemoveTable();
  const heading = useRef<HTMLHeadingElement>(null);
  const [sending, setSending] = useState<Sending>(null);
  const [asking, setAsking] = useState<SentTable | null>(null);
  const problem = (error: unknown) =>
    error instanceof ApiError
      ? tErrors(error.code, { defaultValue: tErrors('http.unexpected') })
      : tErrors('http.unexpected');

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1
            ref={heading}
            tabIndex={-1}
            className="text-xl font-semibold text-foreground outline-none"
          >
            {t('sent.title')}
          </h1>
          <p className="text-sm text-muted-foreground">{t('sent.subtitle')}</p>
        </div>
        {canEdit && (tables.data?.length ?? 0) > 0 && (
          <Button onClick={() => setSending('new')}>
            <Upload aria-hidden className="h-4 w-4" />
            {t('upload.button')}
          </Button>
        )}
      </header>

      {tables.isPending && (
        <div className="flex flex-col gap-3" aria-hidden>
          <Skeleton className="h-28" />
          <Skeleton className="h-28" />
        </div>
      )}
      {tables.isError && (
        <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-4">
          <p role="alert" className="text-sm font-medium text-destructive">
            {problem(tables.error)}
          </p>
          <Button variant="outline" size="sm" onClick={() => void tables.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {tables.data?.length === 0 && (
        <EmptyState
          icon={FileSpreadsheet}
          title={t('sent.empty')}
          description={t('sent.emptyHint')}
          action={
            canEdit && <Button onClick={() => setSending('new')}>{t('upload.button')}</Button>
          }
        />
      )}
      {(tables.data?.length ?? 0) > 0 && (
        <ul className="flex flex-col gap-3">
          {tables.data?.map((table) => (
            <Row
              key={table.name}
              table={table}
              canEdit={canEdit}
              onSend={(mode) => setSending({ table: table.name, mode })}
              onRemove={() => setAsking(table)}
            />
          ))}
        </ul>
      )}

      {sending && (
        <CsvUploadDialog
          open
          onOpenChange={(open) => {
            if (!open) setSending(null);
          }}
          target={sending === 'new' ? undefined : sending}
        />
      )}
      <AlertDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null);
        }}
      >
        <AlertDialogContent
          onCloseAutoFocus={(event) => {
            // The button that opened this may be gone with its table.
            event.preventDefault();
            heading.current?.focus();
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle className="break-words">
              {t('sent.ask', { table: asking?.name })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('sent.askHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          {asking && <UsedBy table={asking} asking />}
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (!asking) return;
                const { name } = asking;
                remove.mutate(name, {
                  onSuccess: () => toast.success(t('sent.removed', { table: name })),
                  onError: (error) => toast.error(problem(error)),
                });
              }}
            >
              {t('sent.remove')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function Row({
  table,
  canEdit,
  onSend,
  onRemove,
}: {
  table: SentTable;
  canEdit: boolean;
  onSend: (mode: 'replace' | 'append') => void;
  onRemove: () => void;
}) {
  const { t, i18n } = useTranslation('connections');
  const { lastImport: last } = table;
  const id = `sent-${table.name}`;
  return (
    <li className="flex flex-col gap-3 rounded-lg border border-border p-4 text-sm">
      <div className="min-w-0">
        <h2 id={id} className="break-words font-semibold">
          {table.name}
        </h2>
        <p className="break-words text-muted-foreground">
          {t('sent.rows', {
            count: table.rowCount,
            rows: new Intl.NumberFormat(i18n.language).format(table.rowCount),
          })}
          {' · '}
          {t('sent.last', {
            file: last.sheet ? `${last.fileName} (${last.sheet})` : last.fileName,
            date: new Date(last.createdAt).toLocaleString(i18n.language, {
              dateStyle: 'short',
              timeStyle: 'short',
            }),
          })}
        </p>
      </div>
      <UsedBy table={table} />
      {canEdit && (
        <div className="flex flex-wrap gap-2">
          {(['append', 'replace'] as const).map((mode) => (
            <Button
              key={mode}
              id={`${id}-${mode}`}
              aria-labelledby={`${id}-${mode} ${id}`}
              variant="outline"
              size="sm"
              onClick={() => onSend(mode)}
            >
              {t(mode === 'append' ? 'upload.modeAppend' : 'upload.updateTable')}
            </Button>
          ))}
          <Button
            id={`${id}-remove`}
            aria-labelledby={`${id}-remove ${id}`}
            variant="ghost"
            size="sm"
            className="text-destructive hover:text-destructive"
            onClick={onRemove}
          >
            {t('sent.remove')}
          </Button>
        </div>
      )}
    </li>
  );
}

const SHOWN = 8;

function UsedBy({ table, asking = false }: { table: SentTable; asking?: boolean }) {
  const { t } = useTranslation(['connections', 'lineage']);
  const { items, hidden } = table.usedBy;
  if (items.length + hidden === 0) {
    return <p className="text-sm text-muted-foreground">{t('sent.unused')}</p>;
  }
  const more = Math.max(0, items.length - SHOWN);
  return (
    <div className="flex min-w-0 flex-col gap-1 text-sm">
      <p className={asking ? 'font-medium' : 'text-muted-foreground'}>
        {t(asking ? 'sent.stops' : 'sent.usedBy')}
      </p>
      <ul className="flex flex-col gap-1">
        {items.slice(0, SHOWN).map((item) => (
          <li key={item.id} className="min-w-0 break-words">
            <Link to={item.href} className="underline underline-offset-4">
              {item.name}
            </Link>{' '}
            <span className="text-muted-foreground">
              {t(
                item.type === 'table'
                  ? 'sent.copy'
                  : item.type === 'dataset'
                    ? 'lineage:types.dataset'
                    : 'lineage:types.widget',
                { count: 1 },
              )}
            </span>
          </li>
        ))}
        {more > 0 && <li>{t('sent.more', { count: more })}</li>}
        {hidden > 0 && <li>{t('sent.hidden', { count: hidden })}</li>}
      </ul>
    </div>
  );
}
