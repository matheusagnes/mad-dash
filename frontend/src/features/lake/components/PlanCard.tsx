/**
 * What a program wants to be copied, and the decision of the person. All of it comes from the plan
 * that the server keeps, and nothing from what the program says that it is.
 */
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { treatmentOf } from '../lib/draft';
import { useSay } from '../lib/say';
import { useDecidePlan, usePlan } from '../queries';
import type { Check, Choice, LakePlan, Treatment } from '../types';
import { ErrorBox, useProblem } from './ErrorBox';

const TREATMENTS: Treatment[] = ['keep', 'mask', 'code', 'leave_out'];

export function PlanCard({ ulid }: { ulid: string }) {
  const plan = usePlan(ulid);
  if (plan.isPending) return <Skeleton className="h-40" />;
  if (plan.isError) return <ErrorBox error={plan.error} retry={plan.refetch} />;
  return <Plan plan={plan.data} />;
}

function Plan({ plan }: { plan: LakePlan }) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const problem = useProblem();
  const decide = useDecidePlan();
  const { choice, before } = plan;
  const how = (one: Choice) =>
    `${say.rhythm(one.schedule)} · ${t(`mode.short.${one.mode}`)}${one.changedColumn ? ` (${one.changedColumn})` : ''}`;
  const settle = (what: 'approve' | 'refuse') =>
    decide.mutate(
      { ulid: plan.ulid, seal: plan.seal, what },
      {
        onSuccess: () => toast.success(t(`plan.did.${what}`)),
        onError: (error) => toast.error(problem(error)),
      },
    );

  return (
    <section
      aria-labelledby={`plan-${plan.ulid}`}
      className="flex min-w-0 flex-col gap-3 rounded-lg border border-border bg-background p-4 text-sm"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h2 id={`plan-${plan.ulid}`} className="min-w-0 break-all font-semibold">
          {t(plan.changes ? 'plan.change' : 'plan.new', { table: plan.sourceTable })}
        </h2>
        <Badge variant={plan.status === 'waiting' ? 'default' : 'secondary'}>
          {t(`plan.status.${plan.status}`)}
        </Badge>
      </div>
      <p className="break-words text-xs text-muted-foreground">
        {t('plan.by', { person: plan.proposedBy ?? '—', when: say.moment(plan.createdAt) })}
      </p>

      <dl className="flex flex-col gap-2">
        <Line name={t('origin')} now={`${plan.dataSourceName} · ${plan.sourceTable}`} />
        <Line name={t('edit.label')} now={choice.label} was={before?.label} />
        <Line name={t('rowsLabel')} now={say.rows(plan.rows)} />
        <Line name={t('how')} now={how(choice)} was={before ? how(before) : undefined} />
        {TREATMENTS.map((treatment) => (
          <Line
            key={treatment}
            name={t(`treatments.${treatment}`)}
            now={columnsOf(choice, treatment)}
            was={before ? columnsOf(before, treatment) : undefined}
          />
        ))}
        <Line
          name={t('edit.checks')}
          now={choice.checks.map((check) => checkOf(check, t)).join('; ')}
          was={before?.checks.map((check) => checkOf(check, t)).join('; ')}
        />
      </dl>

      {plan.status === 'waiting' && (
        <>
          <p className="text-xs text-muted-foreground">
            {t('plan.reads')} {t('plan.until', { when: say.moment(plan.expiresAt) })}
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
              {t('plan.refuse')}
            </Button>
          </div>
        </>
      )}
      {plan.decidedAt && (
        <p className="text-xs text-muted-foreground">
          {t('plan.decided', { person: plan.decidedBy ?? '—', when: say.moment(plan.decidedAt) })}
        </p>
      )}
      {plan.status === 'approved' && plan.tableUlid && (
        <Link to={`/lake/${plan.tableUlid}`} className="w-fit underline underline-offset-4">
          {t('plan.see')}
        </Link>
      )}
    </section>
  );
}

const columnsOf = (choice: Choice, treatment: Treatment) =>
  choice.columns
    .filter((column) => treatmentOf(column) === treatment)
    .map((column) => column.name)
    .join(', ');

const checkOf = (check: Check, t: TFunction<'lake'>) =>
  t(`plan.checks.${check.kind}`, { columns: check.columns.join(', '), limit: check.limit });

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
