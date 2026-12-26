import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { when } from '@/features/account/when';
import { useCurrentRole } from '@/features/organizations/queries';
import { Badge } from '@/shared/ui/badge';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { RUN_STATUSES, TASKS, useRuns, useScheduled } from './api';
import { Listed, Pages, selectClass, SubjectLink } from './parts';

/** What the organization has done with nobody waiting, and what comes next. */
export function BackgroundWorkPage() {
  const { t } = useTranslation('operations');
  const { can, isPending } = useCurrentRole();
  const allowed = can('monitoring');
  if (isPending) return <Skeleton className="h-60 w-full" />;
  if (!allowed) return <EmptyState title={t('center.adminOnly')} />;
  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-8">
      <div>
        <Link to="/operations" className="text-sm text-primary underline underline-offset-4">
          {t('diagnostics.back')}
        </Link>
        <h1 className="mt-4 text-xl font-bold">{t('work.title')}</h1>
        <p className="mt-2 max-w-3xl text-sm text-muted-foreground">{t('work.subtitle')}</p>
      </div>
      <Next />
      <Done />
    </div>
  );
}

function Next() {
  const { t, i18n } = useTranslation('operations');
  const query = useScheduled(true);
  const [all, setAll] = useState(false);
  const items = query.data ?? [];
  const shown = all ? items : items.slice(0, 10);

  return (
    <section aria-labelledby="work-next" className="flex flex-col gap-3">
      <h2 id="work-next" className="text-base font-semibold">
        {t('work.next')}
      </h2>
      <Listed query={query} count={items.length} empty={t('work.nextEmpty')}>
        {shown.map((one) => (
          <li
            key={one.task + one.ulid}
            className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-4 py-3 text-sm"
          >
            <time dateTime={one.nextAt} className="w-36 shrink-0 tabular-nums">
              {when(one.nextAt, i18n.language)}
            </time>
            <span className="min-w-0 flex-1 basis-48">
              <SubjectLink of={one.subject} />
              {one.detail && <span className="text-muted-foreground"> · {one.detail}</span>}
              <span className="block text-xs text-muted-foreground">
                {one.lastAt
                  ? t('work.last', { at: when(one.lastAt, i18n.language) })
                  : t('work.never')}
              </span>
            </span>
            <Badge variant="outline">{t(`work.tasks.${one.task}`)}</Badge>
          </li>
        ))}
      </Listed>
      {items.length > 10 && (
        <button
          type="button"
          className="w-fit text-sm text-primary underline underline-offset-4"
          aria-expanded={all}
          onClick={() => setAll(!all)}
        >
          {all ? t('work.showLess') : t('work.showAll', { count: items.length })}
        </button>
      )}
    </section>
  );
}

const TONES = { done: 'secondary', quiet: 'outline', failed: 'destructive' } as const;

function Done() {
  const { t, i18n } = useTranslation('operations');
  const [task, setTask] = useState('');
  const [status, setStatus] = useState('');
  const [page, setPage] = useState(1);
  const query = useRuns({ task, status, page }, true);
  const items = query.data?.items ?? [];
  const seconds = new Intl.NumberFormat(i18n.language, {
    style: 'unit',
    unit: 'second',
    unitDisplay: 'short',
    maximumFractionDigits: 1,
  });

  return (
    <section aria-labelledby="work-done" className="flex flex-col gap-3">
      <h2 id="work-done" className="text-base font-semibold">
        {t('work.done')}
      </h2>
      <div className="grid grid-cols-2 gap-3 sm:max-w-md">
        <label className="flex min-w-0 flex-col gap-1 text-sm font-medium">
          {t('work.task')}
          <select
            className={selectClass}
            value={task}
            onChange={(event) => {
              setTask(event.target.value);
              setPage(1);
            }}
          >
            <option value="">{t('work.all')}</option>
            {TASKS.map((one) => (
              <option key={one} value={one}>
                {t(`work.tasks.${one}`)}
              </option>
            ))}
          </select>
        </label>
        <label className="flex min-w-0 flex-col gap-1 text-sm font-medium">
          {t('work.status')}
          <select
            className={selectClass}
            value={status}
            onChange={(event) => {
              setStatus(event.target.value);
              setPage(1);
            }}
          >
            <option value="">{t('work.all')}</option>
            {RUN_STATUSES.map((one) => (
              <option key={one} value={one}>
                {t(`work.statuses.${one}`)}
              </option>
            ))}
          </select>
        </label>
      </div>
      <Listed query={query} count={items.length} empty={t('work.empty')}>
        {items.map((one) => (
          <li
            key={one.id}
            className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-4 py-3 text-sm"
          >
            <time dateTime={one.endedAt} className="w-36 shrink-0 tabular-nums">
              {when(one.endedAt, i18n.language)}
            </time>
            <span className="min-w-0 flex-1 basis-48">
              {one.task === 'files' && one.subject === null ? (
                <span className="text-muted-foreground">{t('work.fileOfAPerson')}</span>
              ) : (
                <SubjectLink of={one.subject} />
              )}
              <span className="block text-xs text-muted-foreground">
                {[
                  t(`work.tasks.${one.task}`),
                  seconds.format(one.tookMs / 1000),
                  one.reason &&
                    t(`errors:${one.reason}`, { defaultValue: t('errors:http.unexpected') }),
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </span>
            </span>
            <Badge variant={TONES[one.status]}>{t(`work.statuses.${one.status}`)}</Badge>
          </li>
        ))}
      </Listed>
      <Pages page={page} total={query.data?.total ?? 0} onChange={setPage} />
      <p className="text-xs text-muted-foreground">{t('work.kept')}</p>
    </section>
  );
}
