import { useTranslation } from 'react-i18next';
import { useSay } from '../lib/say';
import type { LakeTable } from '../types';

/** How far the copy that is going on is. Without a number to compare with, only how many rows. */
export function RunProgress({ table, expected }: { table: LakeTable; expected: number | null }) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const run = table.lastRun;
  if (!run || table.state !== 'running') return null;
  const total = run.kind === 'whole' && expected ? Math.max(expected, run.rowsRead) : null;
  const said =
    run.status === 'reading'
      ? total
        ? t('run.readingOf', { rows: say.count(run.rowsRead), total: say.count(total) })
        : t('run.reading', { rows: say.count(run.rowsRead) })
      : t(`run.${run.status}`);

  return (
    <div className="flex flex-col gap-1.5">
      <p className="text-xs text-muted-foreground">{said}</p>
      <div
        role="progressbar"
        aria-label={t('run.progress', { table: table.label })}
        aria-valuetext={said}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={total ? Math.round((run.rowsRead / total) * 100) : undefined}
        className="h-1.5 w-full overflow-hidden rounded-full bg-secondary"
      >
        <div
          className={
            total
              ? 'h-full rounded-full bg-primary transition-[width] motion-reduce:transition-none'
              : 'h-full w-1/3 rounded-full bg-primary/60 motion-safe:animate-pulse'
          }
          style={total ? { width: `${(run.rowsRead / total) * 100}%` } : undefined}
        />
      </div>
    </div>
  );
}
