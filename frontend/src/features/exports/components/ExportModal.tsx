// Asks for a file with all the rows of a table, and lists the ones that were asked for.
import { Download, FileSpreadsheet, Loader2, Trash2, X } from 'lucide-react';
import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { AskedWidget } from '@/features/dashboards/api';
import { downloadBlob } from '@/lib/download';
import { ApiError, errorKey } from '@/lib/http';
import { exportFileName } from '@/shared/export/filename';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  EXPORT_FORMATS,
  type ExportedFile,
  type ExportFormat,
  exportsApi,
  isUnfinished,
} from '../api';
import { useCreateExport, useDeleteExport, useExports } from '../queries';

const isForPeople = (format: ExportFormat) => format === 'pdf' || format === 'html';

interface Props {
  asked: AskedWidget;
  onClose: () => void;
  onCloseAutoFocus?: (event: Event) => void;
}

export function ExportModal({ asked, onClose, onCloseAutoFocus }: Props) {
  const { t, i18n } = useTranslation('exports');
  const [format, setFormat] = useState<ExportFormat>('xlsx');
  const [raw, setRaw] = useState(false);
  const list = useExports();
  const create = useCreateExport(asked);
  const message = useMessage();

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-xl" onCloseAutoFocus={onCloseAutoFocus}>
        <DialogHeader>
          <DialogTitle className="pr-8">{t('title')}</DialogTitle>
          <DialogDescription>{t('description')}</DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(event) => {
            event.preventDefault();
            create.mutate({ format, raw: raw && !isForPeople(format), locale: i18n.language });
          }}
        >
          <fieldset>
            <legend className="mb-2 text-sm font-medium">{t('format')}</legend>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
              {EXPORT_FORMATS.map((option) => (
                <Choice
                  key={option}
                  name="format"
                  checked={format === option}
                  onChoose={() => setFormat(option)}
                >
                  {t(`formats.${option}`)}
                </Choice>
              ))}
            </div>
          </fieldset>
          {/* Nobody reads pages but a person. */}
          {!isForPeople(format) && (
            <fieldset>
              <legend className="mb-2 text-sm font-medium">{t('numbers')}</legend>
              <div className="grid gap-2 sm:grid-cols-2">
                <Choice
                  name="raw"
                  checked={!raw}
                  onChoose={() => setRaw(false)}
                  hint={t('shownHint')}
                >
                  {t('shown')}
                </Choice>
                <Choice name="raw" checked={raw} onChoose={() => setRaw(true)} hint={t('rawHint')}>
                  {t('raw')}
                </Choice>
              </div>
            </fieldset>
          )}
          {create.isError && (
            <p role="alert" className="text-sm text-destructive">
              {message(create.error)}
            </p>
          )}
          <Button
            type="submit"
            disabled={create.isPending}
            className="max-sm:min-h-11 max-sm:w-full"
          >
            {create.isPending ? (
              <Loader2 aria-hidden className="h-4 w-4 animate-spin motion-reduce:animate-none" />
            ) : (
              <FileSpreadsheet aria-hidden className="h-4 w-4" />
            )}
            {t('start')}
          </Button>
        </form>

        <section aria-label={t('files')} className="min-w-0 border-t pt-4">
          <h3 className="mb-2 text-sm font-medium">{t('files')}</h3>
          {list.isPending && <Skeleton className="h-14 w-full" />}
          {list.isError && (
            <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
              {message(list.error)}
              <Button variant="outline" size="sm" onClick={() => void list.refetch()}>
                {t('common:retry')}
              </Button>
            </div>
          )}
          {list.data?.length === 0 && <p className="text-sm text-muted-foreground">{t('empty')}</p>}
          {!!list.data?.length && (
            <ul className="max-h-72 divide-y overflow-y-auto">
              {list.data.map((file) => (
                <File key={file.ulid} file={file} />
              ))}
            </ul>
          )}
        </section>
      </DialogContent>
    </Dialog>
  );
}

function useMessage() {
  const { t } = useTranslation('exports');
  return (error: unknown) =>
    error instanceof ApiError
      ? t(`errors:${errorKey(error)}`, { defaultValue: t('failed') })
      : t('failed');
}

function Choice({
  name,
  checked,
  onChoose,
  hint,
  children,
}: {
  name: string;
  checked: boolean;
  onChoose: () => void;
  hint?: string;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <label className="flex min-h-11 cursor-pointer items-start gap-2 rounded-md border p-3 text-sm focus-within:ring-2 focus-within:ring-ring has-[:checked]:border-primary has-[:checked]:bg-primary/5">
      <input
        type="radio"
        name={name}
        checked={checked}
        onChange={onChoose}
        aria-describedby={hint ? id : undefined}
        className="mt-0.5 accent-primary focus-visible:outline-none"
      />
      <span className="min-w-0">
        {children}
        {hint && (
          <span id={id} className="mt-0.5 block text-xs text-muted-foreground">
            {hint}
          </span>
        )}
      </span>
    </label>
  );
}

function File({ file }: { file: ExportedFile }) {
  const { t, i18n } = useTranslation('exports');
  const [saving, setSaving] = useState(false);
  const remove = useDeleteExport();
  const message = useMessage();
  const unfinished = isUnfinished(file);
  const number = (value: number) => value.toLocaleString(i18n.language);
  const name = `${file.name} (${file.format.toUpperCase()})`;

  const save = async () => {
    setSaving(true);
    try {
      downloadBlob(await exportsApi.file(file.ulid), `${exportFileName(file.name)}.${file.format}`);
    } catch (error) {
      toast.error(message(error));
    } finally {
      setSaving(false);
    }
  };

  // A dashboard is counted by its cards.
  const said = (key: string) => (file.dashboardUlid ? `cards.${key}` : key);
  const told = () => {
    if (file.status === 'waiting') return t('waiting');
    if (file.status === 'failed') {
      return t(`errors:${file.error}`, { defaultValue: t('failed') });
    }
    if (file.status === 'running') {
      return file.total === null
        ? t(said('running'), { rows: number(file.rows) })
        : t(said('runningOf'), { rows: number(file.rows), total: number(file.total) });
    }
    return t(said('ready'), {
      count: file.rows,
      rows: number(file.rows),
      until: new Date(file.expiresAt).toLocaleString(i18n.language, {
        dateStyle: 'short',
        timeStyle: 'short',
      }),
    });
  };

  return (
    <li className="flex items-center gap-2 py-2">
      <div className="min-w-0 flex-1 space-y-1">
        <p className="truncate text-sm">{name}</p>
        <p
          className={
            file.status === 'failed' ? 'text-xs text-destructive' : 'text-xs text-muted-foreground'
          }
        >
          {told()}
        </p>
        {file.status === 'ready' && file.truncated && (
          <p className="text-xs text-muted-foreground">{t('truncated')}</p>
        )}
        {unfinished && (
          <progress
            className="h-1.5 w-full accent-primary"
            aria-label={t('progress', { name })}
            value={file.total ? Math.min(file.rows, file.total) : undefined}
            max={file.total || undefined}
          />
        )}
      </div>
      {file.status === 'ready' && (
        <Button
          variant="outline"
          size="sm"
          className="max-sm:min-h-11"
          disabled={saving}
          aria-label={t('downloadNamed', { name })}
          onClick={() => void save()}
        >
          {saving ? (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin motion-reduce:animate-none" />
          ) : (
            <Download aria-hidden className="h-4 w-4" />
          )}
          {t('download')}
        </Button>
      )}
      <Button
        variant="ghost"
        size="icon"
        className="shrink-0 max-sm:h-11 max-sm:w-11"
        disabled={remove.isPending}
        aria-label={t(unfinished ? 'cancelNamed' : 'deleteNamed', { name })}
        onClick={() =>
          remove.mutate(file.ulid, { onError: (error) => toast.error(message(error)) })
        }
      >
        {unfinished ? (
          <X aria-hidden className="h-4 w-4" />
        ) : (
          <Trash2 aria-hidden className="h-4 w-4" />
        )}
      </Button>
    </li>
  );
}
