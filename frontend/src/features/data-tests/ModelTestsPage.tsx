/** /models/:ulid/tests: what is expected of the numbers of a model, and what was found. */
import {
  ArrowLeft,
  CircleAlert,
  CircleCheck,
  CircleDashed,
  ListChecks,
  Pencil,
  Play,
  Plus,
  Trash2,
} from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams } from 'react-router';
import { useDataset } from '@/features/datasets/queries';
import { definitionOf } from '@/features/datasets/types';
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
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { type DataTest, useDataTests, useRemoveTest, useRunTest } from './api';
import { useProblem } from './problem';
import { TestDialog } from './TestDialog';

export function ModelTestsPage() {
  const { ulid = '' } = useParams<{ ulid: string }>();
  const { t } = useTranslation('dataTests');
  const { t: tCommon } = useTranslation('common');
  const model = useDataset(ulid);
  const tests = useDataTests(ulid);
  const problem = useProblem();
  const [editing, setEditing] = useState<DataTest | 'new' | null>(null);
  const definition = model.data ? definitionOf(model.data) : null;
  const named = (all: { name: string; label?: string | null }[] | undefined) =>
    (all ?? []).map(({ name, label }) => ({ name, label: label || name }));
  const metrics = named(definition?.metrics);
  const segments = named(definition?.segments);
  const failed = model.isError ? model : tests.isError ? tests : null;
  const add = (
    <Button onClick={() => setEditing('new')}>
      <Plus aria-hidden className="h-4 w-4" />
      {t('add')}
    </Button>
  );

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <header className="flex flex-wrap items-start gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={tCommon('back')}>
          <Link to={`/models/${ulid}`}>
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <div className="min-w-0 flex-1 basis-60">
          <h1 className="break-words text-xl font-semibold text-foreground">
            {t('title', { model: model.data?.name ?? '' })}
          </h1>
          <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        {(tests.data?.length ?? 0) > 0 && add}
      </header>

      {failed && (
        <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-4">
          <p role="alert" className="text-sm font-medium text-destructive">
            {problem(failed.error)}
          </p>
          <Button variant="outline" size="sm" onClick={() => void failed.refetch()}>
            {tCommon('retry')}
          </Button>
        </div>
      )}
      {!failed && (tests.isPending || model.isPending) && <Skeleton className="h-40" />}
      {!failed && tests.isSuccess && model.isSuccess && tests.data.length === 0 && (
        <EmptyState
          icon={ListChecks}
          title={t('empty')}
          description={t('emptyHint')}
          action={add}
        />
      )}
      {!failed && tests.isSuccess && tests.data.length > 0 && (
        <ul className="flex flex-col gap-3">
          {tests.data.map((test) => (
            <Row
              key={test.ulid}
              model={ulid}
              test={test}
              metric={metrics.find(({ name }) => name === test.metric)?.label ?? test.metric}
              segment={segments.find(({ name }) => name === test.segment)?.label ?? test.segment}
              edit={() => setEditing(test)}
            />
          ))}
        </ul>
      )}
      {editing && (
        <TestDialog
          model={ulid}
          test={editing === 'new' ? null : editing}
          metrics={metrics}
          segments={segments}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  );
}

const STATES = {
  passed: { icon: CircleCheck, className: 'text-emerald-700 dark:text-emerald-400' },
  broken: { icon: CircleAlert, className: 'text-destructive' },
  failed: { icon: CircleAlert, className: 'text-destructive' },
  none: { icon: CircleDashed, className: 'text-muted-foreground' },
};

function Row({
  model,
  test,
  metric,
  segment,
  edit,
}: {
  model: string;
  test: DataTest;
  metric: string | null;
  segment: string | null;
  edit: () => void;
}) {
  const { t, i18n } = useTranslation('dataTests');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const say = useSay();
  const problem = useProblem();
  const run = useRunTest(model);
  const remove = useRemoveTest(model);
  const wrong = (error: unknown) => toast.error(problem(error));
  const number = new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 6 });
  const { icon: Icon, className } = STATES[test.status ?? 'none'];
  const about = metric ?? t('rows');
  const limits =
    test.least !== null && test.most !== null
      ? t('between', { least: number.format(test.least), most: number.format(test.most) })
      : test.least !== null
        ? t('atLeast', { least: number.format(test.least) })
        : t('atMost', { most: number.format(test.most ?? 0) });

  return (
    <li className="flex flex-col gap-2 rounded-lg border border-border p-4 text-sm">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h2 className="min-w-0 break-words font-semibold">{test.name}</h2>
        <Badge variant="outline" className={`gap-1 ${className}`}>
          <Icon aria-hidden className="h-3.5 w-3.5" />
          {t(`states.${test.status ?? 'none'}`)}
        </Badge>
        <div className="ml-auto flex gap-1">
          <Button
            variant="ghost"
            size="sm"
            disabled={run.isPending}
            onClick={() => run.mutate(test.ulid, { onError: wrong })}
          >
            <Play aria-hidden className="h-4 w-4" />
            {t(run.isPending ? 'running' : 'run')}
          </Button>
          <Button
            variant="ghost"
            size="icon"
            aria-label={t('editOne', { name: test.name })}
            onClick={edit}
          >
            <Pencil aria-hidden className="h-4 w-4" />
          </Button>
          <AlertDialog>
            <AlertDialogTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                aria-label={t('removeOne', { name: test.name })}
                disabled={remove.isPending}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>{t('removeTitle', { name: test.name })}</AlertDialogTitle>
                <AlertDialogDescription>{t('removeHint')}</AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                <AlertDialogAction
                  className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                  onClick={() => remove.mutate(test.ulid, { onError: wrong })}
                >
                  {tCommon('delete')}
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        </div>
      </div>
      <p className="break-words">
        {segment ? t('inSegment', { number: about, segment }) : about}: {limits}
      </p>
      {test.status && (
        <p className="break-words text-muted-foreground">
          {test.value === null
            ? tErrors(test.error ?? '', { defaultValue: t('noAnswer') })
            : t('found', { value: number.format(test.value) })}{' '}
          · {say.moment(test.checkedAt)}
        </p>
      )}
      <p className="text-xs text-muted-foreground">
        {say.rhythm(test.schedule)}
        {test.nextAt && ` · ${t('next', { at: say.moment(test.nextAt) })}`}
      </p>
    </li>
  );
}
