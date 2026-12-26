import {
  AlertTriangle,
  CheckCircle2,
  FileSpreadsheet,
  Loader2,
  Sparkles,
  Upload,
} from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { ApiError } from '@/lib/http';
import { useGenerateXray } from '@/features/browse/queries';
import { xrayLabels } from '@/features/browse/lib/labels';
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
import { isValidTableName, tableNameFrom } from '../lib/preview';
import { uploadsApi } from '../api';
import { UploadHistory } from './UploadHistory';
import type { CsvUploadResult, UploadMode, SpreadsheetPreview, UploadColumnType } from '../types';

/** Mirrors `mad-dash.uploads.max_file_kb` (10 MB) — refuse before the upload. */
const MAX_BYTES = 10 * 1024 * 1024;

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onUploaded?: (result: CsvUploadResult) => void;
  /** The table that the file is for, when it was chosen before. */
  target?: { table: string; mode: 'replace' | 'append' };
}

export function CsvUploadDialog({ open, onOpenChange, onUploaded, target }: Props) {
  const { t } = useTranslation('connections');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const { t: tXray } = useTranslation('xray');
  const navigate = useNavigate();
  const uploadMutation = useUploadCsv();
  const xray = useGenerateXray();
  const [result, setResult] = useState<CsvUploadResult | null>(null);

  const inputRef = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [table, setTable] = useState(target?.table ?? '');
  const [mode, setMode] = useState<UploadMode>(target?.mode ?? 'create');
  const [reviewState, setReviewState] = useState<{
    key: string;
    file: File;
    preview: SpreadsheetPreview | null;
    error: string;
  } | null>(null);
  const [sheet, setSheet] = useState('');
  const [sheets, setSheets] = useState<string[]>([]);
  const [reviewNonce, setReviewNonce] = useState(0);
  const [types, setTypes] = useState<UploadColumnType[]>([]);
  const typeKey = JSON.stringify(types);
  const reviewKey = JSON.stringify([table, mode, sheet, typeKey, reviewNonce]);
  const currentReview =
    reviewState?.key === reviewKey && reviewState.file === file ? reviewState : null;
  const preview = currentReview?.preview ?? null;
  const reviewError = currentReview?.error ?? '';
  const canPreview = !!file && isValidTableName(table) && file.size <= MAX_BYTES && open && !result;
  const reviewing = canPreview && currentReview === null;
  useEffect(() => {
    if (!canPreview || !file) return;
    let current = true;
    const timer = setTimeout(() => {
      void uploadsApi
        .preview({ file, table, mode, sheet, types: JSON.parse(typeKey) })
        .then((value) => {
          if (current) {
            setReviewState({ key: reviewKey, file, preview: value, error: '' });
            setSheets(value.sheets);
          }
        })
        .catch((error: unknown) => {
          if (!current) return;
          const details = error instanceof ApiError ? error.details : undefined;
          const reason = typeof details?.reason === 'string' ? details.reason : 'invalid_file';
          setReviewState({
            key: reviewKey,
            file,
            preview: null,
            error: t(`upload.reasons.${reason}`, { defaultValue: t('upload.error'), ...details }),
          });
        });
    }, 350);
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [file, table, mode, sheet, typeKey, canPreview, t, reviewKey]);
  const [tooBig, setTooBig] = useState(false);
  const [dragging, setDragging] = useState(false);

  const reset = () => {
    setFile(null);
    setTable('');
    setMode('create');
    setReviewState(null);
    setSheet('');
    setSheets([]);
    setTypes([]);
    setTooBig(false);
    setDragging(false);
    setResult(null);
    xray.reset();
  };

  const accept = (picked: File | null | undefined) => {
    if (!picked) return;
    setReviewState(null);
    setTooBig(picked.size > MAX_BYTES);
    setFile(picked);
    if (mode === 'create' || !table) setTable(tableNameFrom(picked.name));
    setSheet('');
    setSheets([]);
    setTypes([]);
  };

  const nameValid = isValidTableName(table);
  const canSubmit =
    file !== null &&
    nameValid &&
    !tooBig &&
    !uploadMutation.isPending &&
    !reviewing &&
    !!preview?.canImport;

  const submit = () => {
    if (!file || !canSubmit) return;
    uploadMutation.mutate(
      {
        file,
        table,
        mode,
        sheet: preview?.sheet ?? undefined,
        types,
        reviewToken: preview?.reviewToken,
      },
      {
        onSuccess: (result) => {
          setResult(result);
          onUploaded?.(result);
        },
        onError: (error) => {
          setReviewNonce((value) => value + 1);
          toast.error(
            error instanceof ApiError
              ? tErrors(error.code, { defaultValue: t('upload.error') })
              : t('upload.error'),
          );
        },
      },
    );
  };

  const close = () => {
    reset();
    onOpenChange(false);
  };

  if (result !== null) {
    const address = { datasource: result.dataSource.ulid, table: result.table };
    return (
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (!next && !xray.isPending) close();
        }}
      >
        <DialogContent className="max-w-xl">
          <DialogHeader>
            <CheckCircle2 aria-hidden className="mb-2 h-8 w-8 text-primary" />
            <DialogTitle>{t('upload.readyTitle')}</DialogTitle>
            <DialogDescription>
              {t('upload.success', { table: result.table, count: result.rowCount })}
            </DialogDescription>
          </DialogHeader>
          <p className="text-sm text-muted-foreground">{t('upload.readyHint')}</p>
          <div className="flex flex-wrap gap-2" aria-label={t('upload.columns')}>
            {result.columns.map((column) => (
              <span key={column.name} className="rounded-md bg-secondary px-2 py-1 text-xs">
                {column.label}
              </span>
            ))}
          </div>
          {xray.isError && (
            <p role="alert" className="text-sm text-destructive">
              {tXray('failed')}
            </p>
          )}
          <div className="flex flex-col gap-2">
            <Button
              disabled={xray.isPending || result.rowCount === 0}
              onClick={() =>
                xray.mutate(
                  {
                    ...address,
                    name: tXray('generatedName', { table: result.table }),
                    labels: xrayLabels(tXray),
                  },
                  {
                    onSuccess: (dashboard) => {
                      close();
                      void navigate(`/dashboards/${dashboard.dashboardUlid}`);
                    },
                  },
                )
              }
            >
              {xray.isPending ? (
                <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
              ) : (
                <Sparkles aria-hidden className="h-4 w-4" />
              )}
              {t('upload.createDashboard')}
            </Button>
            <Button
              variant="outline"
              disabled={xray.isPending}
              onClick={() => {
                close();
                void navigate(`/explore?${new URLSearchParams(address).toString()}`);
              }}
            >
              {t('upload.explore')}
            </Button>
            <Button
              variant="outline"
              disabled={xray.isPending}
              onClick={() => {
                close();
                void navigate(`/kits?${new URLSearchParams(address).toString()}`);
              }}
            >
              {t('kits:title')}
            </Button>
          </div>
          <DialogFooter>
            <Button variant="ghost" disabled={xray.isPending} onClick={close}>
              {t('upload.later')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (uploadMutation.isPending) return;
        if (!next) reset();
        onOpenChange(next);
      }}
    >
      <DialogContent className="max-h-[90vh] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('upload.title')}</DialogTitle>
          <DialogDescription>{t('upload.description')}</DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <UploadHistory
            onUpdate={(target, how) => {
              setTable(target);
              setMode(how);
              setTypes([]);
            }}
          />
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
              if (uploadMutation.isPending) return;
              setDragging(false);
              accept(e.dataTransfer.files?.[0]);
            }}
          >
            <FileSpreadsheet aria-hidden className="h-6 w-6 text-muted-foreground" />
            <p className="text-sm font-medium">{file ? file.name : t('upload.dropzone')}</p>
            <input
              ref={inputRef}
              type="file"
              accept=".csv,.txt,.xlsx,.xls,.ods"
              className="sr-only"
              aria-label={t('upload.fileLabel')}
              disabled={uploadMutation.isPending}
              onChange={(e) => accept(e.target.files?.[0])}
            />
            <Button
              variant="outline"
              size="sm"
              disabled={uploadMutation.isPending}
              onClick={() => inputRef.current?.click()}
            >
              {t('upload.choose')}
            </Button>
            <p className="text-[10px] text-muted-foreground">{t('upload.limits')}</p>
          </div>
          {mode === 'create' && file === null && (
            <p className="text-xs text-muted-foreground">
              {t('upload.atAddress')}{' '}
              <Link className="underline" to="/connectors/new?service=file">
                {t('upload.readAddress')}
              </Link>
            </p>
          )}

          {mode !== 'create' && table && !file && (
            <p className="text-sm" role="status">
              {t(mode === 'append' ? 'upload.appendSelected' : 'upload.updateSelected', { table })}
            </p>
          )}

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
                  disabled={uploadMutation.isPending}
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
                  disabled={uploadMutation.isPending}
                  onChange={(e) => {
                    setMode(e.target.value as UploadMode);
                    setTypes([]);
                  }}
                >
                  <option value="create">{t('upload.modeCreate')}</option>
                  <option value="append">{t('upload.modeAppend')}</option>
                  <option value="replace">{t('upload.modeReplace')}</option>
                </select>
                <p className="text-[10px] text-muted-foreground">{t(`upload.hints.${mode}`)}</p>
              </div>
            </div>
          )}

          {reviewing && (
            <p role="status" className="text-sm">
              {t('upload.reviewing')}
            </p>
          )}
          {types.length > 0 && (
            <Button
              variant="ghost"
              size="sm"
              disabled={uploadMutation.isPending}
              onClick={() => setTypes([])}
            >
              {t('upload.detectTypes')}
            </Button>
          )}
          {reviewError && (
            <p role="alert" className="text-sm text-destructive">
              {reviewError}
            </p>
          )}
          {sheets.length > 0 && (
            <div className="space-y-2">
              <Label htmlFor="upload-sheet">{t('upload.sheet')}</Label>
              <select
                id="upload-sheet"
                className="h-10 w-full rounded-md border bg-background px-3 text-sm"
                value={sheet || preview?.sheet || sheets[0]}
                disabled={uploadMutation.isPending}
                onChange={(event) => {
                  setSheet(event.target.value);
                  setTypes([]);
                }}
              >
                {sheets.map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </div>
          )}
          {preview && !preview.canImport && (
            <p role="alert" className="text-sm text-destructive">
              {preview.missingColumns || preview.extraColumns
                ? t('upload.columnsDiffer')
                : t(mode === 'create' ? 'upload.tableExists' : 'upload.tableMissing')}
              {preview.missingColumns && (
                <span className="mt-1 block break-words">
                  {t('upload.missingColumns')}: {preview.missingColumns.join(', ')}
                </span>
              )}
              {preview.extraColumns && (
                <span className="mt-1 block break-words">
                  {t('upload.extraColumns')}: {preview.extraColumns.join(', ')}
                </span>
              )}
            </p>
          )}
          {preview?.repeated && (
            <p role="alert" className="rounded-lg border border-amber-300 p-3 text-sm">
              {t('upload.repeated')}
            </p>
          )}
          {mode === 'append' && preview?.existing && preview.canImport && (
            <p role="status" className="rounded-lg border p-3 text-sm">
              {t('upload.appendReview', {
                before: preview.existing.rowCount,
                more: preview.rowCount,
                after: preview.existing.rowCount + preview.rowCount,
              })}
            </p>
          )}
          {mode !== 'append' && preview?.existing && (
            <div className="rounded-lg border border-amber-300 p-3 text-sm">
              <p>
                {t('upload.replaceReview', {
                  before: preview.existing.rowCount,
                  after: preview.rowCount,
                })}
              </p>
              <p className="mt-2 break-words text-xs text-muted-foreground">
                {t('upload.previousColumns')}:{' '}
                {preview.existing.columns
                  .map((column) => `${column.name} (${column.type})`)
                  .join(', ')}
              </p>
              <p className="mt-2">{t('upload.replaceImpact')}</p>
            </div>
          )}
          {preview && preview.columns.length > 0 && (
            <div className="space-y-1">
              <p className="text-xs font-medium">
                {t('upload.previewTitle', { count: preview.rows.length })}
              </p>
              <div className="max-h-56 overflow-auto rounded-md border">
                <table className="w-full text-left text-[11px]">
                  <thead className="sticky top-0 bg-secondary">
                    <tr>
                      {preview.columns.map((column, i) => (
                        <th key={i} className="px-2 py-1 font-medium">
                          {column.label}
                          <select
                            aria-label={t('upload.columnType', { column: column.label })}
                            className="mt-1 block max-w-40 rounded border bg-background p-1 text-xs"
                            value={column.type}
                            // The table says what its columns are.
                            disabled={uploadMutation.isPending || mode === 'append'}
                            onChange={(event) =>
                              setTypes(
                                preview.columns.map((entry, index) =>
                                  index === i
                                    ? (event.target.value as UploadColumnType)
                                    : entry.type,
                                ),
                              )
                            }
                          >
                            {(['text', 'integer', 'real', 'date'] as const).map((type) => (
                              <option key={type} value={type}>
                                {t(`upload.types.${type}`)}
                              </option>
                            ))}
                          </select>
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {preview.rows.map((row, i) => (
                      <tr key={i} className="border-t">
                        {preview.columns.map((_, j) => (
                          <td key={j} className="px-2 py-1 text-muted-foreground">
                            {row[j] ?? ''}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <p className="text-xs text-muted-foreground">
                {t('upload.previewHint', { count: preview.rowCount })}
              </p>
              {preview.formulaCount > 0 && (
                <p className="text-xs text-muted-foreground">
                  {t('upload.formulas', { count: preview.formulaCount })}
                </p>
              )}
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={close} disabled={uploadMutation.isPending}>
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
