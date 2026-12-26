/** /transforms/:ulid: a generated table, what it is made of and every time that it was made. */
import { ArrowLeft, Pencil, ScanSearch, RefreshCw, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router';
import { useSay } from '@/features/lake/lib/say';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Output } from '../components/CodeFields';
import { ErrorBox, useProblem } from '../components/ErrorBox';
import { ModelOffer } from '../components/ModelOffer';
import { Opening } from '../components/Opening';
import { StateBadge } from '../components/StateBadge';
import { Tags } from '../components/TagsField';
import { Versions } from '../components/Versions';
import { isRunning, stateOf } from '../lib/state';
import {
  useCancelTransform,
  useLimits,
  useRemoveTransform,
  useStartTransform,
  useTransform,
  useTransformRuns,
} from '../queries';
import type { Transform, TransformRun } from '../types';
import { Fact } from './TransformsPage';

export function TransformPage() {
  const { ulid = '' } = useParams<{ ulid: string }>();
  const made = useTransform(ulid);
  const { t } = useTranslation('common');
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      {made.isPending && <Skeleton className="h-72" />}
      {made.isError && (
        <>
          <ErrorBox error={made.error} retry={made.refetch} />
          <Link to="/transforms" className="w-fit text-sm underline underline-offset-4">
            {t('back')}
          </Link>
        </>
      )}
      {made.isSuccess && <Generated made={made.data} />}
    </div>
  );
}

function Generated({ made }: { made: Transform }) {
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  const say = useSay();
  const problem = useProblem();
  const start = useStartTransform();
  const cancel = useCancelTransform();
  const run = made.lastRun;
  const running = isRunning(made);
  const wrong = (error: unknown) => toast.error(problem(error));

  return (
    <>
      <header className="flex flex-wrap items-center gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={tCommon('back')}>
          <Link to="/transforms">
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <h1 className="min-w-0 break-words text-xl font-semibold text-foreground">{made.label}</h1>
        <StateBadge state={stateOf(made)} />
        <Tags tags={made.tags} />
        <div className="ml-auto flex flex-wrap gap-2">
          {running && run ? (
            <Button
              variant="outline"
              size="sm"
              disabled={cancel.isPending || run.status === 'publishing'}
              onClick={() => cancel.mutate({ ulid: made.ulid, run: run.ulid }, { onError: wrong })}
            >
              {t('run.cancel')}
            </Button>
          ) : (
            <Button
              variant="outline"
              size="sm"
              disabled={start.isPending}
              onClick={() => start.mutate({ ulid: made.ulid, whole: false }, { onError: wrong })}
            >
              <RefreshCw aria-hidden className="h-4 w-4" />
              {t('run.now')}
            </Button>
          )}
          {!running && made.mode === 'changed' && (
            <Button
              variant="outline"
              size="sm"
              disabled={start.isPending}
              onClick={() => start.mutate({ ulid: made.ulid, whole: true }, { onError: wrong })}
            >
              {t('run.whole')}
            </Button>
          )}
          <Button asChild variant="outline" size="sm">
            <Link to={`/transforms/${made.ulid}/edit`}>
              <Pencil aria-hidden className="h-4 w-4" />
              {tCommon('edit')}
            </Link>
          </Button>
          <Remove made={made} />
        </div>
      </header>
      {made.description && (
        <p className="whitespace-pre-wrap break-words text-sm text-muted-foreground">
          {made.description}
        </p>
      )}

      {run && running && (
        <p role="status" className="text-sm text-muted-foreground">
          {t(`run.${run.status}`)} {t('run.leave')}
        </p>
      )}
      {run?.status === 'failed' && <WhatFailed made={made} run={run} />}
      {run?.status === 'published' && run.checks.some((check) => !check.ok) && (
        <section
          role="status"
          className="flex flex-col gap-2 rounded-lg border border-border p-4 text-sm"
        >
          <h2 className="font-semibold">{t('checks.warns')}</h2>
          <Found run={run} />
        </section>
      )}

      {made.publishedAt && (
        <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-4 text-sm">
          <p className="min-w-0 flex-1 basis-52">{t('ready')}</p>
          <Button asChild variant="outline" size="sm">
            <Link to={`/transforms/${made.ulid}/inspect`}>
              <ScanSearch aria-hidden className="h-4 w-4" />
              {t('inspect.open')}
            </Link>
          </Button>
          <Button asChild size="sm">
            <Link
              to={`/browse?datasource=${made.dataSourceUlid}&table=${encodeURIComponent(made.name)}`}
            >
              {t('use')}
            </Link>
          </Button>
        </div>
      )}

      {made.converts && <ModelOffer made={made} model={made.converts} />}

      <dl className="grid grid-cols-2 gap-4 rounded-lg border border-border p-4 text-sm sm:grid-cols-3">
        <Fact name={t('name')} value={made.name} />
        <Fact name={t('last')} value={say.moment(made.publishedAt)} />
        <Fact name={t('rows')} value={made.rows === null ? '—' : say.count(made.rows)} />
        <Fact
          name={t('how.title')}
          value={
            made.mode === 'changed'
              ? t('how.says', { column: made.changedColumn, key: made.key.join(', ') })
              : t('how.short.whole')
          }
        />
        <div className="col-span-2 min-w-0">
          <dt className="text-xs text-muted-foreground">{t('reads')}</dt>
          <dd className="break-words">
            {made.reads
              .filter((name) => !made.from.some((from) => from.label === name))
              .join(', ') || '—'}
            {made.from.map((from) => (
              <Link key={from.ulid} className="ml-2 underline" to={`/transforms/${from.ulid}`}>
                {from.label}
              </Link>
            ))}
          </dd>
        </div>
      </dl>
      <Opening made={made} />

      <section className="flex flex-col gap-3">
        <h2 className="text-sm font-semibold">{made.code === null ? t('query') : 'Python'}</h2>
        {made.code !== null ? (
          <Output text={made.code} />
        ) : made.sql === null ? (
          <p className="text-sm">
            {t('ofQuestion')}{' '}
            {made.datasetUlid && (
              <Link className="underline" to={`/models/${made.datasetUlid}`}>
                {t('openModel')}
              </Link>
            )}
          </p>
        ) : (
          <pre
            tabIndex={0}
            aria-label={t('query')}
            className="max-h-96 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-muted/50 p-3 font-mono text-xs"
          >
            {made.sql}
          </pre>
        )}
      </section>
      <Runs made={made} />
      <Versions made={made} />
    </>
  );
}

function WhatFailed({ made, run }: { made: Transform; run: TransformRun }) {
  const { t } = useTranslation('transforms');
  const { t: tErrors } = useTranslation('errors');
  const say = useSay();
  const limits = useLimits();
  const start = useStartTransform();
  const problem = useProblem();
  const code = run.error ?? '';
  const tooMuch = code === 'transform.too_many_rows' || code === 'query.timeout';

  return (
    <section
      role="alert"
      className="flex flex-col gap-2 rounded-lg border border-destructive/50 p-4 text-sm"
    >
      <h2 className="font-semibold text-destructive">{t('failed.title')}</h2>
      <p>
        {t(`failed.${code}`, {
          rows: say.count(limits.data?.rows ?? 0),
          minutes: Math.round((limits.data?.seconds ?? 0) / 60),
          defaultValue: tErrors(code, { defaultValue: t('failed.other') }),
        })}
      </p>
      <Found run={run} />
      {tooMuch && made.mode === 'whole' && <p>{t('failed.tryChanged')}</p>}
      {run.driverMessage && (
        <pre className="overflow-x-auto whitespace-pre-wrap break-words rounded bg-muted p-2 font-mono text-xs">
          {run.driverMessage}
        </pre>
      )}
      {run.output && <Output text={run.output} />}
      <p className="text-muted-foreground">
        {t(made.publishedAt ? 'failed.stays' : 'failed.nothing')}
      </p>
      {code === 'transform.check_failed' && (
        <Button
          variant="outline"
          size="sm"
          className="self-start"
          disabled={start.isPending}
          onClick={() =>
            start.mutate(
              { ulid: made.ulid, anyway: true },
              { onError: (error) => toast.error(problem(error)) },
            )
          }
        >
          {t('checks.letIn')}
        </Button>
      )}
    </section>
  );
}

/** The checks that were not true, with what they found. */
function Found({ run }: { run: TransformRun }) {
  const { t } = useTranslation('transforms');
  const say = useSay();
  const wrong = run.checks.filter((check) => !check.ok);
  if (wrong.length === 0) return null;
  return (
    <ul className="flex list-disc flex-col gap-0.5 pl-5">
      {wrong.map((check) => (
        <li key={check.kind} className="break-words">
          {t(`checks.found.${check.kind}`, {
            columns: check.columns.join(', '),
            limit: say.count(check.limit),
            found: say.count(check.found),
          })}
        </li>
      ))}
    </ul>
  );
}

function Remove({ made }: { made: Transform }) {
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  const remove = useRemoveTransform();
  const problem = useProblem();
  const navigate = useNavigate();

  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button
          variant="outline"
          size="sm"
          className="text-destructive hover:text-destructive"
          disabled={remove.isPending}
        >
          <Trash2 aria-hidden className="h-4 w-4" />
          {t('remove.button')}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('remove.title', { table: made.label })}</AlertDialogTitle>
          <AlertDialogDescription>{t('remove.description')}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
          <AlertDialogAction
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            onClick={() =>
              remove.mutate(made.ulid, {
                onSuccess: () => {
                  toast.success(t('remove.done'));
                  void navigate('/transforms');
                },
                onError: (error) => toast.error(problem(error)),
              })
            }
          >
            {t('remove.button')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

const PAGE = 20;

function Runs({ made }: { made: Transform }) {
  const { t } = useTranslation('transforms');
  const { t: tErrors } = useTranslation('errors');
  const say = useSay();
  const [page, setPage] = useState(1);
  const runs = useTransformRuns(made, page);

  return (
    <section className="flex flex-col gap-3">
      <h2 className="text-sm font-semibold">{t('runs.title')}</h2>
      {runs.isPending && <Skeleton className="h-24" />}
      {runs.isError && <ErrorBox error={runs.error} retry={runs.refetch} />}
      {runs.isSuccess && runs.data.runs.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('runs.none')}</p>
      )}
      {runs.isSuccess && runs.data.runs.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border text-sm">
          {runs.data.runs.map((run) => (
            <li key={run.ulid} className="flex flex-col gap-0.5 px-3 py-2">
              <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="tabular-nums">{say.moment(run.createdAt)}</span>
                <span className="font-medium">{t(`runs.status.${run.status}`)}</span>
                <span className="text-xs text-muted-foreground">
                  {t(run.scheduled ? 'runs.scheduled' : 'runs.asked')} ·{' '}
                  {t(`how.short.${run.kind}`)} · {say.rows(run.rowsRead)}
                </span>
              </span>
              {run.error && run.status === 'failed' && (
                <span className="text-xs text-destructive">
                  {t(`failed.short.${run.error}`, {
                    defaultValue: tErrors(run.error, { defaultValue: t('failed.other') }),
                  })}
                </span>
              )}
              {run.output && (
                <details className="text-xs">
                  <summary className="w-fit cursor-pointer rounded py-1 text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
                    {t('python.printed')}
                  </summary>
                  <Output text={run.output} />
                </details>
              )}
            </li>
          ))}
        </ul>
      )}
      {runs.isSuccess && runs.data.total > PAGE && (
        <div className="flex justify-end gap-2">
          <Button
            size="sm"
            variant="outline"
            disabled={page === 1}
            onClick={() => setPage(page - 1)}
          >
            {t('runs.newer')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={page * PAGE >= runs.data.total}
            onClick={() => setPage(page + 1)}
          >
            {t('runs.older')}
          </Button>
        </div>
      )}
    </section>
  );
}
