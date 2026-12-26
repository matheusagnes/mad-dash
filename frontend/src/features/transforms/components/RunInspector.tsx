import { useTranslation } from 'react-i18next';
import { useSay } from '@/features/lake/lib/say';
import type { TransformRun } from '../types';
import { Output } from './CodeFields';

/** What one run read, what it made and what its code printed: where to look when a table looks wrong. */
export function RunInspector({ run }: { run: TransformRun }) {
  const { t, i18n } = useTranslation('transforms');
  const say = useSay();
  const read = run.inspection?.read ?? [];
  const made = run.inspection?.made ?? [];
  if (read.length === 0 && made.length === 0 && !run.output) return null;
  const seconds =
    run.startedAt && run.finishedAt
      ? Math.max(0, (Date.parse(run.finishedAt) - Date.parse(run.startedAt)) / 1000)
      : null;
  const share = new Intl.NumberFormat(i18n.language, {
    style: 'percent',
    maximumFractionDigits: 1,
  });
  const time = new Intl.NumberFormat(i18n.language, {
    style: 'unit',
    unit: seconds !== null && seconds >= 120 ? 'minute' : 'second',
    unitDisplay: 'long',
    maximumFractionDigits: 0,
  });

  return (
    <details className="text-xs">
      <summary className="w-fit cursor-pointer rounded py-1 text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
        {t('inspect.open')}
      </summary>
      <div className="flex min-w-0 flex-col gap-4 py-2">
        {seconds !== null && (
          <p>{t('inspect.took', { time: time.format(seconds >= 120 ? seconds / 60 : seconds) })}</p>
        )}
        {read.length > 0 && (
          <div className="flex flex-col gap-1">
            <h3 className="font-medium">{t('inspect.read')}</h3>
            <ul className="flex flex-col gap-0.5">
              {read.map((table) => (
                <li key={table.name} className="flex flex-wrap justify-between gap-x-4">
                  <span className="break-all">{table.name}</span>
                  <span className="tabular-nums text-muted-foreground">{say.rows(table.rows)}</span>
                </li>
              ))}
            </ul>
          </div>
        )}
        {made.length > 0 && (
          <div className="flex min-w-0 flex-col gap-1">
            <h3 className="font-medium">
              {t('inspect.made')} · {say.rows(run.rowsRead)}
            </h3>
            <div
              className="overflow-x-auto"
              tabIndex={0}
              role="region"
              aria-label={t('inspect.made')}
            >
              <table className="w-full text-left">
                <thead className="text-muted-foreground">
                  <tr>
                    <th scope="col" className="py-1 pr-4 font-normal">
                      {t('inspect.column')}
                    </th>
                    <th scope="col" className="py-1 pr-4 font-normal">
                      {t('inspect.type')}
                    </th>
                    <th scope="col" className="py-1 text-right font-normal">
                      {t('inspect.empty')}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {made.map((column) => (
                    <tr key={column.name} className="border-t border-border">
                      <td className="break-all py-1 pr-4">{column.name}</td>
                      <td className="py-1 pr-4 text-muted-foreground">{column.type}</td>
                      <td className="py-1 text-right tabular-nums">
                        {run.rowsRead > 0 ? share.format(column.empty / run.rowsRead) : '—'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}
        {run.output && (
          <div className="flex min-w-0 flex-col gap-1">
            <h3 className="font-medium">{t('python.printed')}</h3>
            <Output text={run.output} />
          </div>
        )}
      </div>
    </details>
  );
}
