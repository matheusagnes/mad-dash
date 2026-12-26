import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { when } from '@/features/account/when';
import { useCurrentRole } from '@/features/organizations/queries';
import { cn } from '@/lib/cn';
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
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { PROBLEMS, useFindings, useTrashFindings, type Finding, type Problem } from './api';
import { DeliveriesList } from './DeliveriesList';
import { Listed, SubjectLink, useErrorText } from './parts';

const VIEWS = [...PROBLEMS, 'deliveries'] as const;

/** What of the organization needs a hand: for administrators, who see all of it. */
export function ContentHealthPage() {
  const { t } = useTranslation('operations');
  const { isAdmin, isPending } = useCurrentRole();
  const [params, setParams] = useSearchParams();
  const view = VIEWS.find((one) => one === params.get('view')) ?? 'failing';

  if (isPending) return <Skeleton className="h-60 w-full" />;
  if (!isAdmin) return <EmptyState title={t('center.adminOnly')} />;
  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-5">
      <Link to="/operations" className="w-fit text-sm text-primary underline underline-offset-4">
        {t('diagnostics.back')}
      </Link>
      <header>
        <h1 className="text-xl font-bold">{t('content.title')}</h1>
        <p className="mt-2 max-w-3xl text-sm text-muted-foreground">{t('content.subtitle')}</p>
      </header>
      <nav aria-label={t('content.title')} className="flex flex-wrap gap-2 border-b pb-4">
        {VIEWS.map((one) => (
          <button
            key={one}
            type="button"
            aria-current={one === view ? 'page' : undefined}
            className={cn(
              'rounded-md px-3 py-2 text-sm font-medium hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
              one === view ? 'bg-accent text-accent-foreground' : 'text-muted-foreground',
            )}
            onClick={() => setParams({ view: one }, { replace: true })}
          >
            {t(`content.views.${one}`)}
          </button>
        ))}
      </nav>
      {view === 'deliveries' ? <DeliveriesList /> : <Findings key={view} problem={view} />}
    </div>
  );
}

function Findings({ problem }: { problem: Problem }) {
  const { t, i18n } = useTranslation('operations');
  const query = useFindings(problem, true);
  const trash = useTrashFindings();
  const errorText = useErrorText();
  const [chosen, setChosen] = useState<string[]>([]);
  const [asking, setAsking] = useState(false);
  const items = query.data?.items ?? [];
  const meta = query.data?.meta;
  const picked = items.filter((one) => chosen.includes(one.ulid));

  const about = (one: Finding) => {
    const day = one.at && when(one.at, i18n.language);
    switch (problem) {
      case 'failing':
        return [
          t(`errors:${one.reason}`, { defaultValue: t('errors:http.unexpected') }),
          t('content.failures', { count: one.failures ?? 0 }),
          t('content.people', { count: one.people ?? 0 }),
          day && t('content.lastFailure', { at: day }),
        ];
      case 'broken':
        return [
          [t(`content.reasons.${one.reason}`), one.missing?.join(', ')].filter(Boolean).join(' '),
        ];
      case 'unused':
        return [day ? t('content.lastSeen', { at: day }) : t('content.neverSeen')];
      case 'duplicated':
        return [
          t('content.sameAs', {
            names: items
              .filter((other) => other.group === one.group && other !== one)
              .map((other) => other.name)
              .join(', '),
          }),
          one.createdAt && t('content.createdAt', { at: when(one.createdAt, i18n.language) }),
        ];
    }
  };

  return (
    <section aria-label={t(`content.views.${problem}`)} className="flex flex-col gap-4">
      <p className="max-w-3xl text-sm text-muted-foreground">
        {t(`content.help.${problem}`, { days: meta?.days ?? '' })}
        {problem === 'unused' &&
          meta?.countedSince &&
          ` ${t('content.countedSince', { at: when(meta.countedSince, i18n.language) })}`}
      </p>
      {picked.length > 0 && (
        <div className="flex flex-wrap items-center gap-3">
          <span role="status" className="text-sm">
            {t('content.chosen', { count: picked.length })}
          </span>
          <Button size="sm" variant="outline" onClick={() => setAsking(true)}>
            {t('content.trash')}
          </Button>
        </div>
      )}
      {trash.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(trash.error)}
        </p>
      )}
      <Listed
        query={query}
        count={items.length}
        empty={
          problem === 'unused' && meta?.countedSince === null
            ? t('content.notCounted')
            : t(`content.empty.${problem}`)
        }
      >
        {items.map((one, at) => (
          <li
            key={one.kind + one.ulid}
            className={cn(
              'flex items-start gap-3 px-4 py-3',
              // The equal ones are together, with a line before each set.
              problem === 'duplicated' &&
                at > 0 &&
                items[at - 1].group !== one.group &&
                '!border-t-4',
            )}
          >
            <input
              type="checkbox"
              className="mt-1 h-4 w-4 shrink-0 accent-primary"
              aria-label={t('content.choose', { name: one.name })}
              checked={chosen.includes(one.ulid)}
              onChange={(event) =>
                setChosen((all) =>
                  event.target.checked
                    ? [...all, one.ulid]
                    : all.filter((ulid) => ulid !== one.ulid),
                )
              }
            />
            <div className="min-w-0 flex-1 text-sm">
              <p className="flex flex-wrap items-center gap-2">
                <SubjectLink of={one} />
                <Badge variant="outline">{t(`governance:subjects.${one.kind}`)}</Badge>
              </p>
              <p className="mt-1 break-words text-xs text-muted-foreground">
                {about(one).filter(Boolean).join(' · ')}
              </p>
            </div>
          </li>
        ))}
      </Listed>
      {meta && meta.total > items.length && (
        <p className="text-xs text-muted-foreground">
          {t('content.first', { shown: items.length, total: meta.total })}
        </p>
      )}
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('content.trashTitle', { count: picked.length })}</AlertDialogTitle>
            <AlertDialogDescription>{t('content.trashHelp')}</AlertDialogDescription>
          </AlertDialogHeader>
          <ul className="max-h-48 list-disc overflow-y-auto pl-5 text-sm">
            {picked.map((one) => (
              <li key={one.ulid}>{one.name}</li>
            ))}
          </ul>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => trash.mutate(picked, { onSuccess: () => setChosen([]) })}
            >
              {t('content.trash')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
