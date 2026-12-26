import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { useSay } from '../lib/say';
import { useDecide } from '../queries';
import type { LakeTable } from '../types';
import { useProblem } from './ErrorBox';

/** What happened the last time, whether what people see changed, and what to do about it. */
export function RunNotice({ table, isAdmin }: { table: LakeTable; isAdmin: boolean }) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const problem = useProblem();
  const decide = useDecide();
  const run = table.lastRun;
  if (!run) return null;
  const shown = table.publishedAt
    ? t('run.stays', { when: say.moment(table.publishedAt) })
    : t('run.nothingYet');

  if (run.status === 'held') {
    const failed = (run.receipt?.checks ?? []).filter((check) => !check.ok);
    const settle = (what: 'publish' | 'discard') =>
      decide.mutate(
        { ulid: table.ulid, run: run.ulid, what },
        {
          onSuccess: () => toast.success(t(`run.${what}ed`)),
          onError: (error) => toast.error(problem(error)),
        },
      );
    return (
      <section
        aria-labelledby="lake-held"
        className="flex flex-col gap-3 rounded-lg border border-amber-500/50 bg-amber-500/5 p-4 text-sm"
      >
        <h2 id="lake-held" className="font-semibold">
          {t('run.held')}
        </h2>
        <ul className="list-disc pl-5">
          {failed.map(({ id, found }) => {
            const check = table.checks.find((one) => one.id === id);
            return (
              <li key={id}>
                {t(`run.checks.${check?.kind ?? 'other'}`, {
                  columns: check?.columns.join(', '),
                  found: say.count(found),
                  count: found,
                })}
              </li>
            );
          })}
        </ul>
        <p className="text-muted-foreground">{shown}</p>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" disabled={decide.isPending} onClick={() => settle('discard')}>
            {t('run.discard')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={decide.isPending}
            onClick={() => settle('publish')}
          >
            {t('run.publish')}
          </Button>
        </div>
      </section>
    );
  }

  // One that is going on may have failed a moment ago, and is trying again.
  if (run.error === null || run.status === 'published') return null;
  const trying = run.status !== 'failed';
  const connection = /^(datasource|query)\.|^lake\.(no_source|table_gone)$/.test(run.error);
  return (
    <section
      role={trying ? 'status' : 'alert'}
      className="flex flex-col items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-4 text-sm"
    >
      <p className="font-medium">
        {t(`problems.${run.error}`, { defaultValue: t('problems.other') })}
      </p>
      <p className="text-muted-foreground">
        {shown} {trying ? t('run.trying') : table.schedule !== null && t('run.next')}
      </p>
      <div className="flex flex-wrap gap-2">
        {connection && (
          <Button asChild size="sm" variant="outline">
            <Link to={`/connections/${table.dataSourceUlid}`}>{t('run.seeConnection')}</Link>
          </Button>
        )}
        {!trying &&
          [
            'lake.source_changed',
            'lake.types_changed',
            'lake.no_key',
            'lake.too_alike',
            'lake.key_repeated',
            'lake.too_costly',
          ].includes(run.error) && (
            <Button asChild size="sm" variant="outline">
              <Link to={`/lake/${table.ulid}/edit`}>{t('run.review')}</Link>
            </Button>
          )}
        {!isAdmin && /^lake\.(engine|store)_/.test(run.error) && (
          <p className="text-muted-foreground">{t('missing.ask')}</p>
        )}
      </div>
    </section>
  );
}
