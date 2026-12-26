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
import { CopyAgain } from '../components/CopyAgain';
import { ErrorBox, useProblem } from '../components/ErrorBox';
import { RunNotice } from '../components/RunNotice';
import { RunProgress } from '../components/RunProgress';
import { Runs } from '../components/Runs';
import { StateBadge } from '../components/StateBadge';
import { treatmentOf } from '../lib/draft';
import { useSay } from '../lib/say';
import { useDecide, useLake, useLakeTable, useRemoveTable, useStart } from '../queries';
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
  const [again, setAgain] = useState(false);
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
          {table.publishedAt && (
            <Button variant="outline" size="sm" disabled={running} onClick={() => setAgain(true)}>
              {t('again.button')}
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

      {again && <CopyAgain table={table} onClose={() => setAgain(false)} />}
      {table.keptFrom && !running && (
        <section
          aria-labelledby="lake-kept"
          className="flex flex-col items-start gap-3 rounded-lg border border-amber-500/50 bg-amber-500/5 p-4 text-sm"
        >
          <div>
            <h2 id="lake-kept" className="font-semibold">
              {t('versions.kept', { when: say.moment(table.keptFrom) })}
            </h2>
            <p className="text-muted-foreground">{t('versions.keptSays')}</p>
          </div>
          <Button
            size="sm"
            disabled={start.isPending}
            onClick={() => start.mutate({ ulid: table.ulid, whole: true }, { onError: wrong })}
          >
            {t('versions.go')}
          </Button>
        </section>
      )}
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
        <Fact
          name={t('next')}
          value={table.schedule && !table.keptFrom ? say.moment(table.nextAt) : '—'}
        />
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
