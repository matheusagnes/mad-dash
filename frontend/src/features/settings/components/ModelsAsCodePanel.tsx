/**
 * Settings › Modelos como código — the browser half of the git workflow.
 *
 * Two things, and deliberately only two:
 *
 *  1. **Download** the organization's semantic layer as a .zip of YAML — the
 *     identical bytes `mad-dash:export` writes, so it can be committed as is.
 *  2. **Upload** one back, look at the dry-run diff, and apply it.
 *
 * The diff is not decoration. Applying an archive can rewrite every model in
 * the organization, so the screen makes the reviewer read what would change
 * before the apply button becomes available at all — created / updated /
 * unchanged / conflicting, with the fields and metrics that moved named one by
 * one. A conflicting file blocks the whole apply: an archive is a coherent
 * description of a semantic layer, and half of it is a state nobody reviewed.
 *
 * WHAT THIS IS NOT: a git client. There is no remote to configure, no token to
 * store and no webhook to receive — the CLI plus your existing CI does the git
 * part, and it is the part your organization has already audited. The commands
 * are printed below so the path from "I clicked a button" to "this runs in CI"
 * is one copy-paste.
 *
 * Roles mirror the API: downloading and reviewing are editor+, applying is
 * admin+. Hiding a control is a courtesy, never the boundary.
 */
import { Download, FileArchive, Loader2, Upload } from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import {
  useApplyModelImport,
  useCurrentOrganization,
  useDownloadModelArchive,
  usePlanModelImport,
} from '../queries';
import type { ModelPlan, ModelPlanEntry, ModelPlanStatus } from '../types';

/** Mirrors `mad-dash.uploads.max_file_kb` — refuse before the upload. */
const MAX_BYTES = 10 * 1024 * 1024;

/** Report order: the destructive outcomes first, the boring ones last. */
const STATUS_ORDER: ModelPlanStatus[] = [
  'conflict',
  'removed',
  'created',
  'updated',
  'unmanaged',
  'unchanged',
];

const STATUS_TONE: Record<ModelPlanStatus, string> = {
  conflict: 'text-destructive',
  removed: 'text-destructive',
  created: 'text-emerald-600 dark:text-emerald-400',
  updated: 'text-amber-600 dark:text-amber-400',
  unmanaged: 'text-muted-foreground',
  unchanged: 'text-muted-foreground',
};

export function ModelsAsCodePanel() {
  const { t } = useTranslation('semanticCode');
  const { t: tCommon } = useTranslation('common');
  const { role, isAdmin } = useCurrentRole();
  const organization = useCurrentOrganization();

  const download = useDownloadModelArchive();
  const plan = usePlanModelImport();
  const apply = useApplyModelImport();

  const inputRef = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [prune, setPrune] = useState(false);
  const [preview, setPreview] = useState<ModelPlan | null>(null);
  const [tooBig, setTooBig] = useState(false);
  const [dragging, setDragging] = useState(false);

  // A viewer cannot even download (the endpoint is editor+), so the section
  // would be nothing but disabled controls. It is hidden instead.
  if (role === 'viewer') return null;

  const message = (error: unknown, fallback: string) =>
    error instanceof ApiError ? errorText(error) : fallback;

  const reset = () => {
    setFile(null);
    setPreview(null);
    setTooBig(false);
    setDragging(false);
    plan.reset();
    apply.reset();
    if (inputRef.current) inputRef.current.value = '';
  };

  const accept = (picked: File | null | undefined) => {
    if (!picked) return;
    setPreview(null);
    plan.reset();
    apply.reset();
    setTooBig(picked.size > MAX_BYTES);
    setFile(picked);
  };

  const review = () => {
    if (!file || tooBig) return;
    plan.mutate(
      { file, prune },
      {
        onSuccess: setPreview,
        onError: (error) => toast.error(message(error, t('import.reviewFailed'))),
      },
    );
  };

  const confirm = () => {
    if (!file || preview === null || preview.conflicts > 0) return;
    apply.mutate(
      { file, prune },
      {
        onSuccess: (result) => {
          toast.success(
            t('import.applied', {
              created: result.counts.created,
              updated: result.counts.updated,
              removed: result.counts.removed,
            }),
          );
          reset();
        },
        onError: (error) => toast.error(message(error, t('import.applyFailed'))),
      },
    );
  };

  const slug = organization.data?.slug ?? 'org';

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold text-foreground">{t('title')}</h2>
        <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
      </header>

      <div className="flex flex-col gap-6 rounded-lg border border-border p-4">
        {/* ---- export ------------------------------------------------- */}
        <div className="flex flex-col gap-2">
          <h3 className="text-sm font-medium text-foreground">{t('export.title')}</h3>
          <p className="text-xs text-muted-foreground">{t('export.help')}</p>
          <div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={download.isPending}
              onClick={() =>
                download.mutate(slug, {
                  onError: (error) => toast.error(message(error, t('export.failed'))),
                })
              }
            >
              {download.isPending ? (
                <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
              ) : (
                <Download aria-hidden className="h-4 w-4" />
              )}
              {t('export.action')}
            </Button>
          </div>
        </div>

        {/* ---- import ------------------------------------------------- */}
        <div className="flex flex-col gap-3 border-t border-border pt-6">
          <h3 className="text-sm font-medium text-foreground">{t('import.title')}</h3>
          <p className="text-xs text-muted-foreground">{t('import.help')}</p>

          {!isAdmin ? (
            <p className="text-xs text-muted-foreground">{t('import.adminOnly')}</p>
          ) : (
            <>
              <div
                className={cn(
                  'flex flex-col items-center gap-2 rounded-lg border border-dashed p-6 text-center transition-colors',
                  dragging && 'border-primary bg-accent',
                )}
                onDragOver={(event) => {
                  event.preventDefault();
                  setDragging(true);
                }}
                onDragLeave={() => setDragging(false)}
                onDrop={(event) => {
                  event.preventDefault();
                  setDragging(false);
                  accept(event.dataTransfer.files?.[0]);
                }}
              >
                <FileArchive aria-hidden className="h-6 w-6 text-muted-foreground" />
                <p className="text-sm font-medium">{file ? file.name : t('import.dropzone')}</p>
                <input
                  ref={inputRef}
                  type="file"
                  accept=".zip,application/zip"
                  className="sr-only"
                  aria-label={t('import.pick')}
                  onChange={(event) => accept(event.target.files?.[0])}
                />
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => inputRef.current?.click()}
                >
                  <Upload aria-hidden className="h-4 w-4" />
                  {t('import.pick')}
                </Button>
              </div>

              {tooBig ? <p className="text-xs text-destructive">{t('import.tooBig')}</p> : null}

              <label className="flex items-start gap-2 text-xs text-muted-foreground">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  checked={prune}
                  onChange={(event) => {
                    setPrune(event.target.checked);
                    setPreview(null);
                  }}
                />
                <span>
                  <span className="font-medium text-foreground">{t('import.prune')}</span>{' '}
                  {t('import.pruneHelp')}
                </span>
              </label>

              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={file === null || tooBig || plan.isPending}
                  onClick={review}
                >
                  {plan.isPending ? <Loader2 aria-hidden className="h-4 w-4 animate-spin" /> : null}
                  {t('import.review')}
                </Button>

                {preview !== null ? (
                  <>
                    <Button
                      type="button"
                      size="sm"
                      disabled={preview.conflicts > 0 || isNoop(preview) || apply.isPending}
                      onClick={confirm}
                    >
                      {apply.isPending ? (
                        <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
                      ) : null}
                      {t('import.apply')}
                    </Button>
                    <Button type="button" size="sm" variant="ghost" onClick={reset}>
                      {tCommon('cancel')}
                    </Button>
                  </>
                ) : null}
              </div>

              {preview !== null ? <PlanReview plan={preview} /> : null}
            </>
          )}
        </div>

        {/* ---- the CLI, which is the real workflow --------------------- */}
        <div className="flex flex-col gap-2 border-t border-border pt-6">
          <h3 className="text-sm font-medium text-foreground">{t('cli.title')}</h3>
          <p className="text-xs text-muted-foreground">{t('cli.help')}</p>
          <pre
            tabIndex={0}
            className="overflow-x-auto rounded-md bg-muted p-3 text-xs text-muted-foreground"
          >
            {`mad-dash mad-dash:export --org=${slug} --out=semantic/
mad-dash mad-dash:validate semantic/
mad-dash mad-dash:import semantic/ --org=${slug} --dry-run`}
          </pre>
          <p className="text-xs text-muted-foreground">{t('cli.noGit')}</p>
        </div>
      </div>
    </section>
  );
}

function isNoop(plan: ModelPlan): boolean {
  return plan.counts.created === 0 && plan.counts.updated === 0 && plan.counts.removed === 0;
}

/**
 * The diff. Unchanged models are counted but never listed — a directory that
 * is mostly unchanged is the normal case, and printing forty "nothing here"
 * rows would bury the three that matter.
 */
function PlanReview({ plan }: { plan: ModelPlan }) {
  const { t } = useTranslation('semanticCode');
  const { t: tErrors } = useTranslation('errors');

  const listed = plan.entries.filter((entry) => entry.status !== 'unchanged');

  return (
    <div className="flex flex-col gap-3 rounded-md border border-border bg-muted/40 p-3">
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
        {STATUS_ORDER.map((status) => (
          <li key={status} className={cn('tabular-nums', STATUS_TONE[status])}>
            <span className="font-medium">{plan.counts[status]}</span> {t(`status.${status}`)}
          </li>
        ))}
      </ul>

      {plan.warnings.map((warning) => (
        <p key={warning.code} className="text-xs text-amber-600 dark:text-amber-400">
          {t(`warnings.${warning.code}`, { defaultValue: warning.message })}
        </p>
      ))}

      {listed.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('diff.noChanges')}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {listed.map((entry) => (
            <li key={entry.model} className="flex flex-col gap-0.5">
              <span className="text-xs">
                <span className={cn('font-medium', STATUS_TONE[entry.status])}>
                  {t(`status.${entry.status}`)}
                </span>{' '}
                <span className="font-mono text-foreground">{entry.model}</span>{' '}
                <span className="text-muted-foreground">{entry.name}</span>
              </span>
              <EntryDetail entry={entry} translateError={tErrors} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function EntryDetail({
  entry,
  translateError,
}: {
  entry: ModelPlanEntry;
  translateError: (key: string, options: { defaultValue: string }) => string;
}) {
  const { t } = useTranslation('semanticCode');

  if (entry.error) {
    return (
      <span className="text-xs text-destructive">
        {translateError(entry.error.code, { defaultValue: t('import.reviewFailed') })}{' '}
        {/* Where it is in the file, for who writes it. */}
        <code className="font-mono">{entry.error.message}</code>
      </span>
    );
  }

  if (!entry.changes || entry.changes.length === 0) return null;

  return (
    <span className="text-xs text-muted-foreground">
      {entry.changes
        .map((change) => {
          const names = [
            ...(change.added ?? []).map((name) => `+${name}`),
            ...(change.removed ?? []).map((name) => `-${name}`),
            ...(change.changed ?? []).map((name) => `~${name}`),
          ];
          const section = t(`sections.${change.section}`, { defaultValue: change.section });

          return names.length === 0 ? section : `${section} (${names.join(' ')})`;
        })
        .join(' · ')}
    </span>
  );
}
