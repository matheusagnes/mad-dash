/** How a goal is doing now. Each one is asked on its own, when it comes into view: the list does not wait. */
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { validateBlock } from '@/shared/blocks/contract/validate';
import { formatCompact } from '@/shared/blocks/format';
import { GOAL_TONES } from '@/shared/blocks/period-goal';
import { blockTexts } from '@/shared/blocks/texts';
import type { Tone } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { type Goal, useGoalNow } from './api';

const DOTS: Record<Tone, string> = {
  pos: 'bg-[var(--pos)]',
  warn: 'bg-[var(--warn)]',
  neg: 'bg-[var(--neg)]',
  neutral: 'bg-muted-foreground',
};

export function GoalNow({ goal }: { goal: Goal }) {
  const { t } = useTranslation('goals');
  const place = useRef<HTMLDivElement>(null);
  const [isSeen, setIsSeen] = useState(false);
  const query = useGoalNow(goal.ulid, isSeen);

  useEffect(() => {
    if (!place.current) return;
    const watcher = new IntersectionObserver(([entry]) => entry.isIntersecting && setIsSeen(true));
    watcher.observe(place.current);
    return () => watcher.disconnect();
  }, []);

  const block = validateBlock(query.data?.block);
  const gauge = block?.type === 'gauge' && block.goal && block.pace ? block : null;
  let shown = <Skeleton className="h-10 w-full" />;
  if (query.isError) {
    shown = (
      <p className="flex flex-wrap items-center gap-2 text-muted-foreground">
        {t('now.failed')}
        <Button variant="link" className="h-auto p-0" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </p>
    );
  } else if (query.data && gauge?.goal && gauge.pace) {
    const { pace, value, format, goal: aim } = gauge;
    const numbers = [
      ['value', value],
      ['target', aim.target],
      ['expected', pace.expected],
      ['projection', pace.projection],
    ] as const;
    shown = (
      <>
        <p className="flex flex-wrap items-center gap-x-2">
          <span className="text-muted-foreground">{t(`now.units.${query.data.unit}`)}</span>
          <span
            aria-hidden
            className={cn('h-2 w-2 shrink-0 rounded-full', DOTS[GOAL_TONES[pace.state]])}
          />
          <span className="font-medium">{blockTexts().goalStates[pace.state]}</span>
        </p>
        <dl className="mt-1.5 flex flex-wrap gap-x-6 gap-y-1.5">
          {numbers.map(
            ([name, number]) =>
              number !== undefined && (
                <div key={name}>
                  <dt className="text-xs text-muted-foreground">{t(`now.${name}`)}</dt>
                  <dd className="tabular-nums">{formatCompact(number, format)}</dd>
                </div>
              ),
          )}
        </dl>
      </>
    );
  } else if (query.isSuccess) {
    shown = <p className="text-muted-foreground">{t('now.none')}</p>;
  }

  return (
    <div ref={place} aria-busy={query.isPending} className="text-sm">
      {shown}
    </div>
  );
}
