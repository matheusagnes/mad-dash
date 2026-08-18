// "Enviar CSV" — the shortest path from a spreadsheet export to a queryable
// table. Pick a file, confirm the table name, look at the first rows, send.
//
// The preview is the whole point of the dialog: it is what turns "upload and
// hope" into "upload". It is also explicitly NOT authoritative — the server
// re-parses the file and owns delimiter, headers, types and caps — so a
// preview that comes back empty or odd never blocks the submit.
//
// `mode` only surfaces once the file is chosen and the user has a name to
// collide with: offering "create or replace" before there is a table name to
// replace would be a question about nothing.
import { AlertTriangle, FileSpreadsheet, Loader2, Upload } from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { ApiError } from '@/lib/http';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { useUploadCsv } from '../queries';
import {
  isValidTableName,
  previewCsv,
  tableNameFrom,
  type CsvPreview,
} from '../lib/preview';
import type { UploadMode } from '../types';

/** Mirrors `mad-dash.uploads.max_file_kb` (10 MB) — refuse before the upload. */
const MAX_BYTES = 10 * 1024 * 1024;

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function CsvUploadDialog({ open, onOpenChange }: Props) {
  const { t } = useTranslation('connections');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const navigate = useNavigate();
  const uploadMutation = useUploadCsv();

  const inputRef = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [table, setTable] = useState('');
  const [mode, setMode] = useState<UploadMode>('create');
  const [preview, setPreview] = useState<CsvPreview | null>(null);
  const [tooBig, setTooBig] = useState(false);
  const [dragging, setDragging] = useState(false);

  const reset = () => {
    setFile(null);
    setTable('');
    setMode('create');
    setPreview(null);
    setTooBig(false);
    setDragging(false);
  };

  const accept = (picked: File | null | undefined) => {
    if (!picked) return;
    setPreview(null);
    setTooBig(picked.size > MAX_BYTES);
    setFile(picked);
    setTable(tableNameFrom(picked.name));
    if (picked.size > MAX_BYTES) return;
    // Preview failures are silent by design — a file we cannot sample locally
    // may still be perfectly loadable server-side.
    void previewCsv(picked)
      .then(setPreview)
      .catch(() => setPreview(null));
  };

  const nameValid = isValidTableName(table);
  const canSubmit = file !== null && nameValid && !tooBig && !uploadMutation.isPending;

  const submit = () => {
    if (!file || !canSubmit) return;
    uploadMutation.mutate(
      { file, table, mode },
      {
        onSuccess: (result) => {
          toast.success(
            t('upload.success', { table: result.table, rows: result.rowCount }),
            {
              action: {
                label: t('upload.openSource'),
                onClick: () => void navigate(`/connections/${result.dataSource.ulid}`),
              },
            },
          );
          reset();
          onOpenChange(false);
        },
        onError: (error) => {
          toast.error(
            error instanceof ApiError
              ? tErrors(error.code, { defaultValue: t('upload.error') })
              : t('upload.error'),
          );
        },
      },
    );
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) reset();
        onOpenChange(next);
      }}
    >
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('upload.title')}</DialogTitle>
          <DialogDescription>{t('upload.description')}</DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <div
            className={cn(
              'flex flex-col items-center gap-2 rounded-lg border border-dashed p-6 text-center transition-colors',
              dragging && 'border-primary bg-accent',
            )}
            onDragOver={(e) => {
              e.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragging(false);
              accept(e.dataTransfer.files?.[0]);
            }}
          >
            <FileSpreadsheet aria-hidden className="h-6 w-6 text-muted-foreground" />
            <p className="text-sm font-medium">{file ? file.name : t('upload.dropzone')}</p>
            <input
              ref={inputRef}
              type="file"
              accept=".csv,text/csv,text/plain"
              className="sr-only"
              aria-label={t('upload.fileLabel')}
              onChange={(e) => accept(e.target.files?.[0])}
            />
            <Button variant="outline" size="sm" onClick={() => inputRef.current?.click()}>
              {t('upload.choose')}
            </Button>
            <p className="text-[10px] text-muted-foreground">{t('upload.limits')}</p>
          </div>

          {tooBig && (
            <p role="alert" className="flex items-center gap-1.5 text-xs text-destructive">
              <AlertTriangle aria-hidden className="h-3.5 w-3.5" />
              {t('upload.tooBig')}
            </p>
          )}

          {file && !tooBig && (
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="md-upload-table">{t('upload.tableLabel')}</Label>
                <Input
                  id="md-upload-table"
                  value={table}
                  aria-invalid={!nameValid}
                  className="font-mono text-xs"
                  onChange={(e) => setTable(e.target.value.toLowerCase())}
                />
                <p
                  className={cn(
                    'text-[10px]',
                    nameValid ? 'text-muted-foreground' : 'text-destructive',
                  )}
                  role={nameValid ? undefined : 'alert'}
                >
                  {nameValid ? t('upload.tableHint') : t('upload.tableInvalid')}
                </p>
              </div>

              <div className="space-y-1">
                <Label htmlFor="md-upload-mode">{t('upload.modeLabel')}</Label>
                <select
                  id="md-upload-mode"
                  className="h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm"
                  value={mode}
                  onChange={(e) => setMode(e.target.value as UploadMode)}
                >
                  <option value="create">{t('upload.modeCreate')}</option>
                  <option value="replace">{t('upload.modeReplace')}</option>
                </select>
                <p className="text-[10px] text-muted-foreground">
                  {mode === 'create' ? t('upload.modeCreateHint') : t('upload.modeReplaceHint')}
                </p>
              </div>
            </div>
          )}

          {preview && preview.headers.length > 0 && (
            <div className="space-y-1">
              <p className="text-xs font-medium">
                {t('upload.previewTitle', { count: preview.rows.length })}
              </p>
              <div className="max-h-56 overflow-auto rounded-md border">
                <table className="w-full text-left text-[11px]">
                  <thead className="sticky top-0 bg-secondary">
                    <tr>
                      {preview.headers.map((header, i) => (
                        <th key={i} className="px-2 py-1 font-medium">
                          {header}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {preview.rows.map((row, i) => (
                      <tr key={i} className="border-t">
                        {preview.headers.map((_, j) => (
                          <td key={j} className="px-2 py-1 text-muted-foreground">
                            {row[j] ?? ''}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <p className="text-[10px] text-muted-foreground">{t('upload.previewHint')}</p>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={uploadMutation.isPending}
          >
            {tCommon('cancel')}
          </Button>
          <Button onClick={submit} disabled={!canSubmit}>
            {uploadMutation.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Upload className="h-4 w-4" />
            )}
            {t('upload.submit')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
