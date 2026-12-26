/**
 * A table that a program wants to be made or changed, and the decision of the person. All of it comes
 * from the plan that the server keeps, and nothing from what the program says that it is.
 */
import { useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useSay } from '@/features/lake/lib/say';
import { PHONE, useMediaQuery } from '@/lib/use-media-query';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { transformsApi } from '../api';
import { FlowList } from '../flow/FlowList';
import { FlowMap } from '../flow/FlowMap';
import { useDecideTransformPlan, useTransformPlan } from '../queries';
import type { PlannedTable, TransformPlan } from '../types';
import { ErrorBox, useProblem } from './ErrorBox';

export function TransformPlanCard({ ulid }: { ulid: string }) {
  const plan = useTransformPlan(ulid);
  if (plan.isPending) return <Skeleton className="h-40" />;
  if (plan.isError) return <ErrorBox error={plan.error} retry={plan.refetch} />;
  return <Plan plan={plan.data} />;
}

function Plan({ plan }: { plan: TransformPlan }) {
  const { t } = useTranslation('transforms');
  const { t: tLake } = useTranslation('lake');
  const say = useSay();
  const problem = useProblem();
  const decide = useDecideTransformPlan();
  const { wish, before } = plan;
  const isWaiting = plan.status === 'waiting';
  const settle = (what: 'approve' | 'refuse') =>
    decide.mutate(
      { ulid: plan.ulid, seal: plan.seal, what },
      {
        onSuccess: () => toast.success(t(`plan.did.${what}`)),
        onError: (error) => toast.error(problem(error)),
      },
    );
  const line = (name: string, of: (one: PlannedTable) => string) => (
    <Line name={name} now={of(wish)} was={before ? of(before) : undefined} />
  );

  return (
    <section
      aria-labelledby={`plan-${plan.ulid}`}
      className="flex min-w-0 flex-col gap-3 rounded-lg border border-border bg-background p-4 text-sm"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h2 id={`plan-${plan.ulid}`} className="min-w-0 break-words font-semibold">
          {t(plan.changes ? 'plan.change' : 'plan.new', { table: before?.label ?? wish.label })}
        </h2>
        <Badge variant={isWaiting ? 'default' : 'secondary'}>
          {tLake(`plan.status.${plan.status}`)}
        </Badge>
      </div>
      <p className="break-words text-xs text-muted-foreground">
        {tLake('plan.by', { person: plan.proposedBy ?? '—', when: say.moment(plan.createdAt) })}
      </p>

      <dl className="flex flex-col gap-2">
        {line(t('name'), (one) => one.name)}
        {line(t('label'), (one) => one.label)}
        {line(t('plan.description'), (one) => one.description ?? '')}
        <div className="grid gap-x-3 sm:grid-cols-[9rem_1fr]">
          <dt className="text-xs text-muted-foreground sm:pt-0.5">{t('plan.columns')}</dt>
          <dd>
            <div
              role="group"
              aria-label={t('plan.columns')}
              // There may be hundreds of them, and the decision is below.
              tabIndex={0}
              className="max-h-40 overflow-y-auto break-words rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {plan.columns.join(', ')}
            </div>
          </dd>
        </div>
        {line(t('how.title'), (one) => t(`how.short.${one.mode}`))}
        {line(t('plan.changedColumn'), (one) => one.changedColumn ?? '')}
        {line(t('plan.key'), (one) => one.key.join(', '))}
        {line(t('plan.overlap'), (one) => (one.overlap > 0 ? say.count(one.overlap) : ''))}
        {line(t('plan.tags'), (one) => one.tags.join(', '))}
        {line(t('plan.checks'), (one) =>
          one.checks.map((check) => checkOf(check, tLake)).join('; '),
        )}
      </dl>

      {wish.sql === null ? (
        <p>{t('plan.sameQuestion')}</p>
      ) : (
        <>
          {before?.datasetUlid && <p>{t('plan.wasQuestion')}</p>}
          <Query sql={wish.sql} was={before?.sql === wish.sql ? null : (before?.sql ?? null)} />
        </>
      )}

      {isWaiting && (
        <>
          <p className="text-xs text-muted-foreground">
            {t('whoSees')} {tLake('plan.until', { when: say.moment(plan.expiresAt) })}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" disabled={decide.isPending} onClick={() => settle('approve')}>
              {t(plan.changes ? 'plan.approveChange' : 'plan.approve')}
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={decide.isPending}
              onClick={() => settle('refuse')}
            >
              {tLake('plan.refuse')}
            </Button>
          </div>
        </>
      )}
      {plan.decidedAt && (
        <p className="text-xs text-muted-foreground">
          {tLake('plan.decided', {
            person: plan.decidedBy ?? '—',
            when: say.moment(plan.decidedAt),
          })}
        </p>
      )}
      {plan.status === 'approved' && plan.transformUlid && (
        <Link
          to={`/transforms/${plan.transformUlid}`}
          className="w-fit underline underline-offset-4"
        >
          {t('plan.see')}
        </Link>
      )}
    </section>
  );
}

const checkOf = (check: PlannedTable['checks'][number], t: TFunction<'lake'>) =>
  t(`plan.checks.${check.kind}`, { columns: check.columns.join(', '), limit: check.limit });

/** The query as the blocks that it has, and its text, which is what is approved. */
function Query({ sql, was }: { sql: string; was: string | null }) {
  const { t } = useTranslation('transforms');
  const isPhone = useMediaQuery(PHONE);
  const [chosen, setChosen] = useState<string | null>(null);
  const read = useQuery({
    queryKey: ['transforms', 'flow', sql],
    queryFn: () => transformsApi.flow(sql),
    staleTime: Infinity,
    gcTime: 60_000,
  });
  const isBlocks = read.data !== undefined && read.data.blocks.some(({ kind }) => kind !== 'sql');
  const shown = read.data && { flow: read.data, chosen, unfinished: null, onChoose: setChosen };
  return (
    <div className="flex min-w-0 flex-col gap-3">
      {isBlocks && shown && (isPhone ? <FlowList {...shown} /> : <FlowMap {...shown} />)}
      <Text name={t('query')} sql={sql} isOpen={!isBlocks || was !== null} />
      {was !== null && <Text name={t('plan.queryNow')} sql={was} isOpen />}
    </div>
  );
}

function Text({ name, sql, isOpen }: { name: string; sql: string; isOpen: boolean }) {
  return (
    <details open={isOpen}>
      <summary className="cursor-pointer text-xs font-medium">{name}</summary>
      <pre
        // It scrolls, and somebody without a mouse has to get there.
        tabIndex={0}
        role="region"
        aria-label={name}
        className="mt-2 max-h-72 overflow-auto whitespace-pre-wrap break-words rounded-md bg-muted p-3 font-mono text-xs"
      >
        {sql}
      </pre>
    </details>
  );
}

/** What it would be, and what it is now when that is another thing. */
function Line({ name, now, was }: { name: string; now: string; was?: string }) {
  const { t } = useTranslation('lake');
  const differs = was !== undefined && was !== now;
  if (now === '' && !differs) return null;
  return (
    <div className="grid gap-x-3 sm:grid-cols-[9rem_1fr]">
      <dt className="text-xs text-muted-foreground sm:pt-0.5">{name}</dt>
      <dd className="min-w-0 break-words">
        <span className={differs ? 'font-medium' : undefined}>{now === '' ? '—' : now}</span>
        {differs && (
          <span className="block text-xs text-muted-foreground">
            {t('plan.was', { value: was === '' ? '—' : was })}
          </span>
        )}
      </dd>
    </div>
  );
}
