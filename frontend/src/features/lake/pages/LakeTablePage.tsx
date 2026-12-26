/** /lake/:ulid: a copy, how it is, what was done with each column and every time it was copied. */
import { ArrowLeft, Pencil, RefreshCw, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router';
import { useDatasources, useDatasourceSchema } from '@/features/datasources/queries';
import { useCurrentRole } from '@/features/organizations/queries';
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
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { ChangesNotice } from '../components/ChangesNotice';
import { ErrorBox, useProblem } from '../components/ErrorBox';
import { RunNotice } from '../components/RunNotice';
import { RunProgress } from '../components/RunProgress';
import { StateBadge } from '../components/StateBadge';
import { treatmentOf } from '../lib/draft';
import { useSay } from '../lib/say';
import { useDecide, useLake, useLakeTable, useRemoveTable, useRuns, useStart } from '../queries';
import type { LakeTable } from '../types';
import { Fact } from './LakePage';

export function LakeTablePage() {
  const { ulid = '' } = useParams<{ ulid: string }>();
  const { t } = useTranslation('common');
  const table = useLakeTable(ulid);
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      {table.isPending && <Skeleton className="h-72" />}
      {table.isError && (
        <ErrorBox error={table.error} retry={table.refetch}>
          <Button asChild variant="outline" size="sm">
            <Link to="/lake">{t('back')}</Link>
          </Button>
        </ErrorBox>
      )}
      {table.isSuccess && <Copy table={table.data} />}
    </div>
  );
}

function Copy({ table }: { table: LakeTable }) {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  const { isAdmin } = useCurrentRole();
  const say = useSay();
  const problem = useProblem();
  const navigate = useNavigate();
  const lake = useLake();
  const sources = useDatasources();
  const schema = useDatasourceSchema(table.dataSourceUlid);
  const start = useStart();
  const decide = useDecide();
  const remove = useRemoveTable();
  const source = sources.data?.find((one) => one.ulid === table.dataSourceUlid);
  const run = table.lastRun;
  const running = table.state === 'running';
  const inLake = lake.data?.dataSourceUlid;
  const expected =
    schema.data?.schema.tables.find((one) => one.name === table.sourceTable)?.rowCount ??
    table.rows;
  const wrong = (error: unknown) => toast.error(problem(error));

  return (
    <>
      <header className="flex flex-wrap items-center gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={tCommon('back')}>
          <Link to="/lake">
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <h1 className="min-w-0 break-words text-xl font-semibold text-foreground">{table.label}</h1>
        <StateBadge state={table.state} />
        <div className="ml-auto flex flex-wrap gap-2">
          {running && run ? (
            <Button
              variant="outline"
              size="sm"
              disabled={decide.isPending}
              onClick={() =>
                decide.mutate(
                  { ulid: table.ulid, run: run.ulid, what: 'cancel' },
                  { onError: wrong },
                )
              }
            >
              {t('run.cancel')}
            </Button>
          ) : (
            <Button
              variant="outline"
              size="sm"
              disabled={start.isPending}
              onClick={() => start.mutate({ ulid: table.ulid }, { onError: wrong })}
            >
              <RefreshCw aria-hidden className="h-4 w-4" />
              {t('run.now')}
            </Button>
          )}
          <Button asChild variant="outline" size="sm">
            <Link to={`/lake/${table.ulid}/edit`}>
              <Pencil aria-hidden className="h-4 w-4" />
              {tCommon('edit')}
            </Link>
          </Button>
          {isAdmin && (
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
                  <AlertDialogTitle>{t('remove.title', { table: table.label })}</AlertDialogTitle>
                  <AlertDialogDescription>{t('remove.description')}</AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                  <AlertDialogAction
                    className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                    onClick={() =>
                      remove.mutate(table.ulid, {
                        onSuccess: () => {
                          toast.success(t('remove.done'));
                          void navigate('/lake');
                        },
                        onError: wrong,
                      })
                    }
                  >
                    {t('remove.button')}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          )}
        </div>
      </header>

      <RunNotice table={table} isAdmin={isAdmin} />
      <ChangesNotice table={table} />
      <RunProgress table={table} expected={expected} />
      {running && <p className="text-sm text-muted-foreground">{t('run.leave')}</p>}

      {inLake && table.publishedAt && (
        <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-4 text-sm">
          <p className="min-w-0 flex-1">{t('ready')}</p>
          <Button asChild size="sm">
            <Link to={`/browse?datasource=${inLake}&table=${encodeURIComponent(table.name)}`}>
              {t('use')}
            </Link>
          </Button>
        </div>
      )}

      <dl className="grid grid-cols-2 gap-4 rounded-lg border border-border p-4 text-sm sm:grid-cols-3">
        <div className="min-w-0">
          <dt className="text-xs text-muted-foreground">{t('origin')}</dt>
          <dd className="break-words">
            <Link className="underline" to={`/connections/${table.dataSourceUlid}`}>
              {source?.name ?? '—'}
            </Link>{' '}
            · {table.sourceTable}
          </dd>
        </div>
        <Fact name={t('last')} value={say.moment(table.publishedAt)} />
        <Fact name={t('next')} value={table.schedule ? say.moment(table.nextAt) : '—'} />
        <Fact name={t('rowsLabel')} value={table.rows === null ? '—' : say.count(table.rows)} />
        <Fact name={t('space')} value={say.size(table.bytes)} />
        <Fact
          name={t('how')}
          value={`${say.rhythm(table.schedule)} · ${t(`mode.short.${table.mode}`)}`}
        />
      </dl>

      <Runs table={table} />

      <section className="flex flex-col gap-3">
        <h2 className="text-sm font-semibold">{t('edit.columns')}</h2>
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border text-sm">
          {table.columns.map((column) => (
            <li key={column.name} className="flex flex-wrap items-center gap-2 px-3 py-2">
              <span className="min-w-0 break-all">{column.name}</span>
              {column.personal !== '' && (
                <Badge variant="outline" className="text-amber-700 dark:text-amber-400">
                  {t(`personal.${column.personal}`)}
                </Badge>
              )}
              {column.from && (
                <span className="min-w-0 break-all text-xs text-muted-foreground">
                  {t('columns.sourceName', { name: column.from })}
                </span>
              )}
              {column.gone && <Badge variant="outline">{t('columns.gone')}</Badge>}
              <span className="ml-auto text-xs text-muted-foreground">
                {t(`treatments.${treatmentOf(column)}`)}
              </span>
            </li>
          ))}
        </ul>
      </section>
    </>
  );
}

const PAGE = 20;

function Runs({ table }: { table: LakeTable }) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const [page, setPage] = useState(1);
  const runs = useRuns(table, page);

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
                  {t(`mode.short.${run.kind}`)} · {say.rows(run.rowsRead)}
                </span>
              </span>
              {run.receipt && run.receipt.removed > 0 && (
                <span className="text-xs text-muted-foreground">
                  {t('runs.removed', {
                    count: run.receipt.removed,
                    rows: say.count(run.receipt.removed),
                  })}
                </span>
              )}
              {run.error && run.status === 'failed' && (
                <span className="text-xs text-destructive">
                  {t(`problems.${run.error}`, { defaultValue: t('problems.other') })}
                </span>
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
